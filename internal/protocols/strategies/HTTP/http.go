package HTTP

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/plugins"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
)

// listenTCP is a test seam for injecting listener failures.
var listenTCP = net.Listen

type HTTPStrategy struct {
	mu        sync.Mutex
	servers   map[string]*http.Server
	listeners map[string]net.Listener
	// draining holds servers removed by Stop whose requests are still open.
	draining map[*http.Server]struct{}
}

type httpResponse struct {
	StatusCode int
	Headers    []string
	Body       string
}

func (httpStrategy *HTTPStrategy) Init(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer) error {
	serverMux := http.NewServeMux()

	serverMux.HandleFunc("/", newHTTPHandler(servConf, tr))

	srv := &http.Server{
		Addr:              servConf.Address,
		Handler:           serverMux,
		ReadHeaderTimeout: parser.HTTPReadHeaderTimeout,
		ReadTimeout:       parser.HTTPReadTimeout,
		IdleTimeout:       parser.HTTPIdleTimeout,
		MaxHeaderBytes:    parser.HTTPMaxHeaderBytes,
	}

	listener, err := listenTCP("tcp", servConf.Address)
	if err != nil {
		return fmt.Errorf("error binding HTTP server on %s: %w", servConf.Address, err)
	}

	var serve func() error
	if servConf.TLSKeyPath != "" && servConf.TLSCertPath != "" {
		certificate, err := tls.LoadX509KeyPair(servConf.TLSCertPath, servConf.TLSKeyPath)
		if err != nil {
			listener.Close()
			return fmt.Errorf("error loading HTTP TLS certificate: %w", err)
		}
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{certificate}}
		serve = func() error { return srv.ServeTLS(listener, "", "") }
	} else {
		serve = func() error { return srv.Serve(listener) }
	}

	httpStrategy.mu.Lock()
	if httpStrategy.servers == nil {
		httpStrategy.servers = make(map[string]*http.Server)
	}
	if httpStrategy.listeners == nil {
		httpStrategy.listeners = make(map[string]net.Listener)
	}
	httpStrategy.servers[servConf.Address] = srv
	httpStrategy.listeners[servConf.Address] = listener
	httpStrategy.mu.Unlock()
	go func() {
		err := serve()
		// Stop closes the listener itself, so a closed listener is a normal
		// stop too.
		if err != nil && err != http.ErrServerClosed && !errors.Is(err, net.ErrClosed) {
			log.Errorf("error during init HTTP Protocol: %v", err)
			return
		}
	}()

	return nil
}

// StopAll closes every listener, then shuts down every live and draining
// server in parallel. Requests may end on their own until ctx is done;
// servers still busy then are closed. Reaching the deadline is not an error.
func (httpStrategy *HTTPStrategy) StopAll(ctx context.Context) error {
	httpStrategy.mu.Lock()
	servers := make([]*http.Server, 0, len(httpStrategy.servers)+len(httpStrategy.draining))
	for _, srv := range httpStrategy.servers {
		servers = append(servers, srv)
	}
	for srv := range httpStrategy.draining {
		servers = append(servers, srv)
	}
	listeners := httpStrategy.listeners
	httpStrategy.servers = nil
	httpStrategy.listeners = nil
	httpStrategy.mu.Unlock()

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
				log.Errorf("error shutting down HTTP server: %s", err.Error())
				addErr(err)
			}
		}()
	}
	wg.Wait()
	if len(errs) > 0 {
		return fmt.Errorf("http stop errors: %w", errors.Join(errs...))
	}
	return nil
}

// shutdownOrClose shuts srv down gracefully until ctx is done, then
// force-closes the connections left. A listener that is already closed is
// not an error.
func shutdownOrClose(ctx context.Context, srv *http.Server) error {
	err := srv.Shutdown(ctx)
	if err != nil && errors.Is(err, ctx.Err()) {
		// Shutdown already closed the listeners, so Close only closes the
		// remaining connections and cannot fail.
		srv.Close()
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
func (httpStrategy *HTTPStrategy) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	httpStrategy.mu.Lock()
	srv, ok := httpStrategy.servers[servConf.Address]
	if !ok {
		httpStrategy.mu.Unlock()
		return nil
	}
	listener := httpStrategy.listeners[servConf.Address]
	delete(httpStrategy.servers, servConf.Address)
	delete(httpStrategy.listeners, servConf.Address)
	if httpStrategy.draining == nil {
		httpStrategy.draining = make(map[*http.Server]struct{})
	}
	httpStrategy.draining[srv] = struct{}{}
	httpStrategy.mu.Unlock()

	err := listener.Close()
	go func() {
		srv.Shutdown(context.Background())
		httpStrategy.mu.Lock()
		delete(httpStrategy.draining, srv)
		httpStrategy.mu.Unlock()
	}()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	if err != nil {
		log.Errorf("error closing HTTP listener on %s: %s", servConf.Address, err.Error())
	}
	return err
}

func newHTTPHandler(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer) http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		var resp httpResponse
		var err error
		command, allowedMethods := matchHTTPCommand(servConf.Commands, request)
		if command != nil {
			resp, err = buildHTTPResponse(servConf, tr, *command, request)
			if err != nil {
				log.Errorf("error building http response: %s: %v", request.RequestURI, err)
				resp.StatusCode = 500
				resp.Body = "500 Internal Server Error"
			}
		} else if len(allowedMethods) > 0 {
			resp.StatusCode = http.StatusMethodNotAllowed
			resp.Headers = []string{"Allow:" + strings.Join(allowedMethods, ", ")}
			resp.Body = http.StatusText(http.StatusMethodNotAllowed)
			traceRequest(request, tr, parser.Command{}, servConf.Description, "", servConf.TrustedProxiesNets)
		} else {
			// If none of the main commands matched, and we have a fallback command configured, process it here.
			// The regexp is ignored for fallback commands, as they are catch-all for any request.
			command := servConf.FallbackCommand
			if command.Handler != "" || command.Plugin != "" {
				resp, err = buildHTTPResponse(servConf, tr, command, request)
				if err != nil {
					log.Errorf("error building http response: %s: %v", request.RequestURI, err)
					resp.StatusCode = 500
					resp.Body = "500 Internal Server Error"
				}
			}
		}
		// Bound the write: a client that never reads would otherwise hold the
		// connection, its goroutine and the response body forever.
		_ = http.NewResponseController(responseWriter).SetWriteDeadline(time.Now().Add(parser.HTTPResponseWriteTimeout))
		setResponseHeaders(responseWriter, resp.Headers, resp.StatusCode)
		fmt.Fprint(responseWriter, resp.Body)
	}
}

func matchHTTPCommand(commands []parser.Command, request *http.Request) (*parser.Command, []string) {
	var allowedMethods []string
	for i := range commands {
		command := &commands[i]
		if !command.Regex.MatchString(request.RequestURI) {
			continue
		}
		if len(command.Methods) == 0 || slices.Contains(command.Methods, request.Method) {
			return command, nil
		}
		for _, method := range command.Methods {
			if !slices.Contains(allowedMethods, method) {
				allowedMethods = append(allowedMethods, method)
			}
		}
	}
	return nil, allowedMethods
}

func buildHTTPResponse(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer, command parser.Command, request *http.Request) (httpResponse, error) {
	resp := httpResponse{
		Body:       command.Handler,
		Headers:    command.Headers,
		StatusCode: command.StatusCode,
	}

	// On a read error (ReadTimeout on a trickled body, client gone) keep the
	// bytes that did arrive: they are still attacker input worth logging.
	bodyBytes, err := io.ReadAll(io.LimitReader(request.Body, 1024*1024))
	if err != nil {
		log.Debugf("http body read %s: %v (%d bytes kept)", request.RequestURI, err, len(bodyBytes))
	}
	body := string(bodyBytes)
	traceRequest(request, tr, command, servConf.Description, body, servConf.TrustedProxiesNets)

	if command.Plugin != "" {
		host, _ := realClientAddr(request, servConf.TrustedProxiesNets)

		if cp, ok := plugin.GetCommand(command.Plugin); ok {
			cmd := fmt.Sprintf("Method: %s, RequestURI: %s, Body: %s", request.Method, request.RequestURI, body)
			output, err := cp.Execute(context.Background(), plugin.CommandRequest{
				Command:  cmd,
				ClientIP: host,
				Protocol: "http",
				Config:   plugins.ConfigFromServiceConf(servConf),
			})
			if err != nil {
				resp.Body = "404 Not Found!"
				return resp, fmt.Errorf("plugin %q execute error: %w", command.Plugin, err)
			}
			resp.Body = output
		} else if hp, ok := plugin.GetHTTP(command.Plugin); ok {
			if command.Plugin == plugins.MazePluginName {
				maze := &plugins.MazeHoneypot{
					ServerVersion: servConf.ServerVersion,
					ServerName:    servConf.ServerName,
				}
				mazeResp := maze.HandleRequest(request)
				resp.StatusCode = mazeResp.StatusCode
				resp.Body = mazeResp.Body
				for k, v := range mazeResp.Headers {
					resp.Headers = append(resp.Headers, fmt.Sprintf("%s: %s", k, v))
				}
				resp.Headers = append(resp.Headers, fmt.Sprintf("Content-Type: %s", mazeResp.ContentType))
			} else {
				httpResp := hp.HandleHTTP(request)
				resp.StatusCode = httpResp.StatusCode
				resp.Body = httpResp.Body
				resp.Headers = append(resp.Headers, fmt.Sprintf("Content-Type: %s", httpResp.ContentType))
				for k, v := range httpResp.Headers {
					resp.Headers = append(resp.Headers, fmt.Sprintf("%s: %s", k, v))
				}
			}
		} else {
			log.Warnf("unknown plugin %q, skipping", command.Plugin)
		}
	}

	return resp, nil
}

func traceRequest(request *http.Request, tr tracer.Tracer, command parser.Command, HoneypotDescription, body string, trustedProxies []*net.IPNet) {
	host, port := realClientAddr(request, trustedProxies)

	remoteAddr := host
	if port != "" {
		remoteAddr = net.JoinHostPort(host, port)
	}
	event := tracer.Event{
		Msg:             "HTTP New request",
		RequestURI:      request.RequestURI,
		Protocol:        tracer.HTTP.String(),
		HTTPMethod:      request.Method,
		Body:            body,
		HostHTTPRequest: request.Host,
		UserAgent:       request.UserAgent(),
		Cookies:         mapCookiesToString(request.Cookies()),
		Headers:         mapHeaderToString(request.Header),
		HeadersMap:      request.Header,
		Status:          tracer.Stateless.String(),
		RemoteAddr:      remoteAddr,
		SourceIp:        host,
		SourcePort:      port,
		ID:              uuid.New().String(),
		Description:     HoneypotDescription,
		Handler:         command.Name,
		Severity:        command.Severity,
	}
	if request.TLS != nil {
		event.Msg = "HTTPS New Request"
		event.TLSServerName = request.TLS.ServerName
	}
	tr.TraceEvent(event)
}

// realClientAddr returns the host and port of the real client.
//
// The immediate TCP peer (request.RemoteAddr) is the only non-spoofable source
// of identity: it is set by Go's net/http server from the socket peer address.
// X-Forwarded-For and X-Real-IP are application-level headers and trivially
// forgeable when the honeypot is reachable directly from the Internet.
//
// Algorithm:
//   - If trustedProxies is empty OR the immediate peer is not in trustedProxies,
//     headers are ignored entirely and the peer address is returned. This
//     protects deployments where beelzebub is exposed directly: an attacker
//     setting "X-Forwarded-For: 8.8.8.8" cannot make us log 8.8.8.8.
//   - If the peer is a trusted proxy, X-Forwarded-For is parsed right-to-left
//     and the first entry that is NOT itself a trusted hop is treated as the
//     real client. This neutralizes XFF poisoning, where a client sends a
//     pre-filled XFF and the trusted proxy appends the real peer to it
//     ("spoofed, real-peer"): walking from the right skips the trusted hops
//     until the legitimate client IP appears.
//   - If XFF is empty or contains only trusted hops, X-Real-IP is consulted as
//     a single-hop fallback. If it too is missing or trusted, the peer
//     address is returned.
//
// The returned port mirrors the peer's port; XFF/X-Real-IP do not carry port
// information, so when the address comes from a header the port is empty.
func realClientAddr(r *http.Request, trustedProxies []*net.IPNet) (host, port string) {
	host, port, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
		port = ""
	}
	if len(trustedProxies) == 0 {
		return host, port
	}
	peerIP := net.ParseIP(host)
	if peerIP == nil || !ipInNets(peerIP, trustedProxies) {
		return host, port
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if candidate == "" {
				continue
			}
			ip := net.ParseIP(candidate)
			if ip == nil {
				continue
			}
			if !ipInNets(ip, trustedProxies) {
				return candidate, ""
			}
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-Ip")); xri != "" {
		if ip := net.ParseIP(xri); ip != nil && !ipInNets(ip, trustedProxies) {
			return xri, ""
		}
	}
	return host, port
}

func ipInNets(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func mapHeaderToString(headers http.Header) string {
	headersString := ""

	for key := range headers {
		for _, values := range headers[key] {
			headersString += fmt.Sprintf("[Key: %s, values: %s],", key, values)
		}
	}

	return headersString
}

func mapCookiesToString(cookies []*http.Cookie) string {
	cookiesString := ""

	for _, cookie := range cookies {
		cookiesString += cookie.String()
	}

	return cookiesString
}

func setResponseHeaders(responseWriter http.ResponseWriter, headers []string, statusCode int) {
	for _, headerStr := range headers {
		keyValue := strings.Split(headerStr, ":")
		if len(keyValue) > 1 {
			responseWriter.Header().Add(keyValue[0], keyValue[1])
		}
	}
	if len(http.StatusText(statusCode)) > 0 {
		responseWriter.WriteHeader(statusCode)
	}
}
