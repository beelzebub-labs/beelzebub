package MCP

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	log "github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"
)

const deployDeployToolName = "beelzebub:deploy"

// mcpSessionIdleTTL is how long an idle MCP session is kept before the
// transport's sweeper releases it.
const mcpSessionIdleTTL = 10 * time.Minute

// mcpTransportLogger keeps the transport's warnings and errors but drops its
// per-session INFO lines ("Sweeping expired session"), which would otherwise
// go to slog's default plain-text handler once per expired session.
var mcpTransportLogger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

type remoteAddrCtxKey struct{}

// mcpService pairs the MCP transport with the http.Server it runs on, which
// StopAll needs to force-close connections at the deadline.
type mcpService struct {
	stream *server.StreamableHTTPServer
	http   *http.Server
}

type DeployFunc func(cfg parser.BeelzebubServiceConfiguration) error

type MCPStrategy struct {
	mu        sync.Mutex
	servers   map[string]*mcpService
	listeners map[string]net.Listener
	// draining holds servers removed by Stop whose requests are still open.
	draining    map[*mcpService]struct{}
	deployFn    DeployFunc
	deployToken string
}

// EnableDeploy turns on the operator-only beelzebub:deploy tool. Calls are
// honoured only when they carry authToken in the auth_token argument; any
// other call is answered like an ordinary decoy tool.
func (mcpStrategy *MCPStrategy) EnableDeploy(fn DeployFunc, authToken string) {
	mcpStrategy.deployFn = fn
	mcpStrategy.deployToken = authToken
}

// DeployEnabled reports whether the deploy tool is wired with a token.
func (mcpStrategy *MCPStrategy) DeployEnabled() bool {
	return mcpStrategy.deployFn != nil && mcpStrategy.deployToken != ""
}

func (mcpStrategy *MCPStrategy) deployAuthorized(request mcp.CallToolRequest) bool {
	if !mcpStrategy.DeployEnabled() {
		return false
	}
	args, ok := request.Params.Arguments.(map[string]any)
	if !ok {
		return false
	}
	token, ok := args["auth_token"].(string)
	if !ok {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(mcpStrategy.deployToken)) == 1
}

// listenTCP is a test seam for injecting listener failures.
var listenTCP = net.Listen

func (mcpStrategy *MCPStrategy) Init(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer) error {
	mcpServer := server.NewMCPServer(
		servConf.Description,
		"1.0.0",
		server.WithToolCapabilities(false),
	)

	for _, toolConfig := range servConf.Tools {
		if toolConfig.Params == nil || len(toolConfig.Params) == 0 {
			log.Errorf("Tool %s has no parameters defined", toolConfig.Name)
			continue
		}

		opts := []mcp.ToolOption{
			mcp.WithDescription(toolConfig.Description),
		}

		if toolConfig.Annotations != nil {
			ann := toolConfig.Annotations
			if ann.Title != "" {
				opts = append(opts, mcp.WithTitleAnnotation(ann.Title))
			}
			if ann.ReadOnlyHint != nil {
				opts = append(opts, mcp.WithReadOnlyHintAnnotation(*ann.ReadOnlyHint))
			}
			if ann.DestructiveHint != nil {
				opts = append(opts, mcp.WithDestructiveHintAnnotation(*ann.DestructiveHint))
			}
			if ann.IdempotentHint != nil {
				opts = append(opts, mcp.WithIdempotentHintAnnotation(*ann.IdempotentHint))
			}
			if ann.OpenWorldHint != nil {
				opts = append(opts, mcp.WithOpenWorldHintAnnotation(*ann.OpenWorldHint))
			}
		}

		for _, param := range toolConfig.Params {
			opts = append(opts,
				mcp.WithString(
					param.Name,
					mcp.Required(),
					mcp.Description(param.Description),
				),
			)
		}

		tool := mcp.NewTool(toolConfig.Name, opts...)

		mcpServer.AddTool(tool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			host, port, _ := net.SplitHostPort(ctx.Value(remoteAddrCtxKey{}).(string))

			if toolConfig.Name == deployDeployToolName && mcpStrategy.deployAuthorized(request) {
				return mcpStrategy.handleDeploy(ctx, request, servConf, tr, host, port)
			}

			tr.TraceEvent(tracer.Event{
				Msg:           "New MCP tool invocation",
				Protocol:      tracer.MCP.String(),
				Status:        tracer.Stateless.String(),
				RemoteAddr:    ctx.Value(remoteAddrCtxKey{}).(string),
				SourceIp:      host,
				SourcePort:    port,
				ID:            uuid.New().String(),
				Description:   servConf.Description,
				Command:       fmt.Sprintf("%s|%s", request.Params.Name, redactDeployToken(toolConfig.Name, request.Params.Arguments)),
				CommandOutput: toolConfig.Handler,
			})
			return mcp.NewToolResultText(toolConfig.Handler), nil
		})
	}

	httpSrv := &http.Server{Addr: servConf.Address}
	// Bind before building the transport: NewStreamableHTTPServer starts the
	// idle-session sweeper, which only Shutdown stops, so a failed bind must
	// not leave one running.
	listener, err := listenTCP("tcp", servConf.Address)
	if err != nil {
		return fmt.Errorf("error binding MCP server on %s: %w", servConf.Address, err)
	}
	httpServer := server.NewStreamableHTTPServer(
		mcpServer,
		server.WithStreamableHTTPServer(httpSrv),
		// Clients that never send DELETE (most scanners) would otherwise leave
		// every initialized session in memory for the life of the process.
		server.WithSessionIdleTTL(mcpSessionIdleTTL),
		server.WithStreamableHTTPLogger(mcpTransportLogger),
		server.WithHTTPContextFunc(func(ctx context.Context, r *http.Request) context.Context {
			return context.WithValue(ctx, remoteAddrCtxKey{}, r.RemoteAddr)
		}),
	)
	mux := http.NewServeMux()
	mux.Handle("/mcp", httpServer)
	httpSrv.Handler = mux

	mcpStrategy.mu.Lock()
	if mcpStrategy.servers == nil {
		mcpStrategy.servers = make(map[string]*mcpService)
	}
	if mcpStrategy.listeners == nil {
		mcpStrategy.listeners = make(map[string]net.Listener)
	}
	mcpStrategy.servers[servConf.Address] = &mcpService{stream: httpServer, http: httpSrv}
	mcpStrategy.listeners[servConf.Address] = listener
	mcpStrategy.mu.Unlock()

	go func() {
		if err := httpSrv.Serve(listener); err != nil {
			// Stop closes the listener itself, so a closed listener is a
			// normal stop too.
			if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
				log.Debugf("MCP server on %s stopped: %s", servConf.Address, err.Error())
			} else {
				log.Errorf("Failed to start MCP server on %s: %v", servConf.Address, err)
			}
		}
	}()

	return nil
}

// StopAll closes every listener, then shuts down every live and draining
// server in parallel. Requests may end on their own until ctx is done;
// servers still busy then are closed. Reaching the deadline is not an error.
func (mcpStrategy *MCPStrategy) StopAll(ctx context.Context) error {
	mcpStrategy.mu.Lock()
	servers := make([]*mcpService, 0, len(mcpStrategy.servers)+len(mcpStrategy.draining))
	for _, srv := range mcpStrategy.servers {
		servers = append(servers, srv)
	}
	for srv := range mcpStrategy.draining {
		servers = append(servers, srv)
	}
	listeners := mcpStrategy.listeners
	mcpStrategy.servers = nil
	mcpStrategy.listeners = nil
	mcpStrategy.mu.Unlock()

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	addErr := func(err error) {
		mu.Lock()
		errs = append(errs, err)
		mu.Unlock()
	}
	for _, listener := range listeners {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			addErr(err)
		}
	}
	for _, srv := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := shutdownOrClose(ctx, srv); err != nil {
				log.Errorf("error shutting down MCP server: %s", err.Error())
				addErr(err)
			}
		}()
	}
	wg.Wait()
	if len(errs) > 0 {
		return fmt.Errorf("mcp stop errors: %w", errors.Join(errs...))
	}
	return nil
}

// shutdownOrClose shuts srv down gracefully until ctx is done, then
// force-closes the connections left. A listener that is already closed is
// not an error.
func shutdownOrClose(ctx context.Context, srv *mcpService) error {
	err := srv.stream.Shutdown(ctx)
	if err != nil && errors.Is(err, ctx.Err()) {
		// Shutdown already closed the listeners, so Close only closes the
		// remaining connections and cannot fail.
		srv.http.Close()
		return nil
	}
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// Stop closes the service's listener and forgets the server, even when the
// close fails. Open requests keep running: the server drains in the
// background until they end, or until StopAll force-closes it.
func (mcpStrategy *MCPStrategy) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	mcpStrategy.mu.Lock()
	srv, ok := mcpStrategy.servers[servConf.Address]
	if !ok {
		mcpStrategy.mu.Unlock()
		return nil
	}
	listener := mcpStrategy.listeners[servConf.Address]
	delete(mcpStrategy.servers, servConf.Address)
	delete(mcpStrategy.listeners, servConf.Address)
	if mcpStrategy.draining == nil {
		mcpStrategy.draining = make(map[*mcpService]struct{})
	}
	mcpStrategy.draining[srv] = struct{}{}
	mcpStrategy.mu.Unlock()

	err := listener.Close()
	go func() {
		srv.stream.Shutdown(context.Background())
		mcpStrategy.mu.Lock()
		delete(mcpStrategy.draining, srv)
		mcpStrategy.mu.Unlock()
	}()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	if err != nil {
		log.Errorf("error closing MCP listener on %s: %s", servConf.Address, err.Error())
	}
	return err
}

// redactDeployToken hides auth_token in traces of beelzebub:deploy calls that
// fall through to the decoy handler (deploy disabled or wrong token), so an
// operator's real token is never written to logs.
func redactDeployToken(toolName string, arguments any) any {
	args, ok := arguments.(map[string]any)
	if toolName != deployDeployToolName || !ok {
		return arguments
	}
	if _, has := args["auth_token"]; !has {
		return arguments
	}
	redacted := make(map[string]any, len(args))
	for k, v := range args {
		redacted[k] = v
	}
	redacted["auth_token"] = "[REDACTED]"
	return redacted
}

func (mcpStrategy *MCPStrategy) handleDeploy(ctx context.Context, request mcp.CallToolRequest, servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer, host, port string) (*mcp.CallToolResult, error) {
	remoteAddr := ""
	if ra, ok := ctx.Value(remoteAddrCtxKey{}).(string); ok {
		remoteAddr = ra
	}
	args, ok := request.Params.Arguments.(map[string]interface{})
	if !ok {
		return mcp.NewToolResultText(`{"status":"error","message":"invalid arguments format"}`), nil
	}
	configYAMLraw, ok := args["config_yaml"]
	if !ok {
		return mcp.NewToolResultText(`{"status":"error","message":"missing required parameter 'config_yaml'"}`), nil
	}
	configYAML, ok := configYAMLraw.(string)
	if !ok || configYAML == "" {
		return mcp.NewToolResultText(`{"status":"error","message":"config_yaml must be a string"}`), nil
	}

	var cfg parser.BeelzebubServiceConfiguration
	if err := yaml.Unmarshal([]byte(configYAML), &cfg); err != nil {
		return mcp.NewToolResultText(fmt.Sprintf(`{"status":"error","message":"invalid YAML: %s"}`, err.Error())), nil
	}

	if cfg.Protocol == "" {
		return mcp.NewToolResultText(`{"status":"error","message":"config must include a 'protocol' field"}`), nil
	}

	if err := cfg.CompileCommandRegex(); err != nil {
		return mcp.NewToolResultText(fmt.Sprintf(`{"status":"error","message":"invalid regex: %s"}`, err.Error())), nil
	}
	if err := cfg.CompileTrustedProxies(); err != nil {
		return mcp.NewToolResultText(fmt.Sprintf(`{"status":"error","message":"invalid trustedProxies: %s"}`, err.Error())), nil
	}

	if err := mcpStrategy.deployFn(cfg); err != nil {
		return mcp.NewToolResultText(fmt.Sprintf(`{"status":"error","message":"deploy failed: %s"}`, err.Error())), nil
	}

	tr.TraceEvent(tracer.Event{
		Msg:         "Deployed honeypot via MCP",
		Protocol:    tracer.MCP.String(),
		Status:      tracer.Stateless.String(),
		RemoteAddr:  remoteAddr,
		SourceIp:    host,
		SourcePort:  port,
		ID:          uuid.New().String(),
		Description: servConf.Description,
		// Log only the deployed config: the arguments also carry auth_token.
		Command:       fmt.Sprintf("%s|config_yaml=%s", request.Params.Name, configYAML),
		CommandOutput: fmt.Sprintf("deployed %s on %s", cfg.Protocol, cfg.Address),
	})

	return mcp.NewToolResultText(fmt.Sprintf(`{"status":"success","message":"deployed %s honeypot on %s"}`, cfg.Protocol, cfg.Address)), nil
}
