package SSH

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/historystore"
	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/plugins"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"

	"github.com/gliderlabs/ssh"
	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
	"golang.org/x/term"
)

type SSHStrategy struct {
	Sessions    *historystore.HistoryStore
	servers     map[string]*ssh.Server
	serverReady map[string]<-chan struct{}
	listeners   map[string]net.Listener
	// draining holds servers removed by Stop whose sessions are still open.
	draining    map[*ssh.Server]struct{}
	serversMu   sync.RWMutex
	cleanerOnce sync.Once
}

type readyListener struct {
	net.Listener
	ready     chan struct{}
	readyOnce *sync.Once
}

func (l *readyListener) Accept() (net.Conn, error) {
	l.readyOnce.Do(func() { close(l.ready) })
	return l.Listener.Accept()
}

// serveSSH is a test seam for injecting Serve failures.
var serveSSH = (*ssh.Server).Serve

func (sshStrategy *SSHStrategy) Init(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer) error {
	server := sshStrategy.newServer(servConf, tr)

	ln, err := net.Listen("tcp", servConf.Address)
	if err != nil {
		return err
	}
	ready := make(chan struct{}, 1)
	readyOnce := &sync.Once{}
	server.Addr = ln.Addr().String()

	sshStrategy.serversMu.Lock()
	if sshStrategy.servers == nil {
		sshStrategy.servers = make(map[string]*ssh.Server)
	}
	if sshStrategy.serverReady == nil {
		sshStrategy.serverReady = make(map[string]<-chan struct{})
	}
	if sshStrategy.listeners == nil {
		sshStrategy.listeners = make(map[string]net.Listener)
	}
	sshStrategy.servers[servConf.Address] = server
	sshStrategy.serverReady[servConf.Address] = ready
	sshStrategy.listeners[servConf.Address] = ln
	sshStrategy.serversMu.Unlock()

	go func() {
		defer readyOnce.Do(func() { close(ready) })
		err := serveSSH(server, &readyListener{Listener: ln, ready: ready, readyOnce: readyOnce})
		if err != nil {
			// Stop closes the listener itself, so a closed listener is a
			// normal stop too.
			if errors.Is(err, ssh.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
				log.Debugf("SSH server on %s stopped: %s", servConf.Address, err.Error())
			} else {
				log.Errorf("error during init SSH Protocol: %s", err.Error())
			}
		}
	}()
	return nil
}

func handleSession(sess ssh.Session, servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer, sessions *historystore.HistoryStore) {
	tr = tracer.WithContext(sess.Context(), tr)
	uuidSession := uuid.New()

	host, port, _ := net.SplitHostPort(sess.RemoteAddr().String())
	sessionKey := "SSH" + host + sess.User()

	if sess.RawCommand() != "" {
		var histories []plugins.Message
		if sessions.HasKey(sessionKey) {
			histories = sessions.Query(sessionKey)
		}
		for _, command := range servConf.Commands {
			if command.Regex.MatchString(sess.RawCommand()) {
				commandOutput := command.Handler
				if command.Plugin != "" {
					if cp, ok := plugin.GetCommand(command.Plugin); ok {
						output, err := cp.Execute(context.Background(), plugin.CommandRequest{
							Command:  sess.RawCommand(),
							ClientIP: host,
							Protocol: "ssh",
							History:  plugins.MessagesToPlugin(histories),
							Config:   plugins.ConfigFromServiceConf(servConf),
						})
						if err != nil {
							log.Errorf("plugin %q execute error: %s", command.Plugin, err.Error())
							commandOutput = "command not found"
						} else {
							commandOutput = output
						}
					} else {
						log.Warnf("unknown plugin %q, skipping", command.Plugin)
					}
				}
				var newEntries []plugins.Message
				newEntries = append(newEntries, plugins.Message{Role: plugins.USER.String(), Content: sess.RawCommand()})
				newEntries = append(newEntries, plugins.Message{Role: plugins.ASSISTANT.String(), Content: commandOutput})
				sessions.Append(sessionKey, newEntries...)

				sess.Write(append([]byte(commandOutput), '\n'))

				tr.TraceEvent(tracer.Event{
					Msg:           "SSH Raw Command",
					Protocol:      tracer.SSH.String(),
					RemoteAddr:    sess.RemoteAddr().String(),
					SourceIp:      host,
					SourcePort:    port,
					Status:        tracer.Start.String(),
					ID:            uuidSession.String(),
					Environ:       strings.Join(sess.Environ(), ","),
					User:          sess.User(),
					Description:   servConf.Description,
					Command:       sess.RawCommand(),
					CommandOutput: commandOutput,
					Handler:       command.Name,
				})
				return
			}
		}
	}

	tr.TraceEvent(tracer.Event{
		Msg:         "New SSH Terminal Session",
		Protocol:    tracer.SSH.String(),
		RemoteAddr:  sess.RemoteAddr().String(),
		SourceIp:    host,
		SourcePort:  port,
		Status:      tracer.Start.String(),
		ID:          uuidSession.String(),
		Environ:     strings.Join(sess.Environ(), ","),
		User:        sess.User(),
		Description: servConf.Description,
	})

	terminal := term.NewTerminal(sess, buildPrompt(sess.User(), servConf.ServerName))
	var histories []plugins.Message
	if sessions.HasKey(sessionKey) {
		histories = sessions.Query(sessionKey)
	}

	for {
		commandInput, err := terminal.ReadLine()
		if err != nil {
			break
		}
		if commandInput == "exit" {
			break
		}
		for _, command := range servConf.Commands {
			if command.Regex.MatchString(commandInput) {
				commandOutput := command.Handler
				if command.Plugin != "" {
					if cp, ok := plugin.GetCommand(command.Plugin); ok {
						output, err := cp.Execute(context.Background(), plugin.CommandRequest{
							Command:  commandInput,
							ClientIP: host,
							Protocol: "ssh",
							History:  plugins.MessagesToPlugin(histories),
							Config:   plugins.ConfigFromServiceConf(servConf),
						})
						if err != nil {
							log.Errorf("plugin %q execute error: %s", command.Plugin, err.Error())
							commandOutput = "command not found"
						} else {
							commandOutput = output
						}
					} else {
						log.Warnf("unknown plugin %q, skipping", command.Plugin)
					}
				}
				var newEntries []plugins.Message
				newEntries = append(newEntries, plugins.Message{Role: plugins.USER.String(), Content: commandInput})
				newEntries = append(newEntries, plugins.Message{Role: plugins.ASSISTANT.String(), Content: commandOutput})
				sessions.Append(sessionKey, newEntries...)
				histories = append(histories, newEntries...)

				terminal.Write(append([]byte(commandOutput), '\n'))

				tr.TraceEvent(tracer.Event{
					Msg:           "SSH Terminal Session Interaction",
					RemoteAddr:    sess.RemoteAddr().String(),
					SourceIp:      host,
					SourcePort:    port,
					Status:        tracer.Interaction.String(),
					Command:       commandInput,
					CommandOutput: commandOutput,
					ID:            uuidSession.String(),
					Protocol:      tracer.SSH.String(),
					Description:   servConf.Description,
					Handler:       command.Name,
				})
				break
			}
		}
	}

	tracer.TraceFinalEvent(sess.Context(), tr, tracer.Event{
		Msg:      "End SSH Session",
		Status:   tracer.End.String(),
		ID:       uuidSession.String(),
		Protocol: tracer.SSH.String(),
	})
}

// newServer builds the service's SSH server with its handlers, without a
// listener.
func (sshStrategy *SSHStrategy) newServer(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer) *ssh.Server {
	if sshStrategy.Sessions == nil {
		sshStrategy.Sessions = historystore.NewHistoryStore()
	}
	sshStrategy.cleanerOnce.Do(func() {
		go sshStrategy.Sessions.HistoryCleaner()
	})

	return &ssh.Server{
		Addr:        servConf.Address,
		MaxTimeout:  time.Duration(servConf.DeadlineTimeoutSeconds) * time.Second,
		IdleTimeout: time.Duration(servConf.DeadlineTimeoutSeconds) * time.Second,
		Version:     servConf.ServerVersion,
		Handler: func(sess ssh.Session) {
			handleSession(sess, servConf, tr, sshStrategy.Sessions)
		},
		PasswordHandler: func(ctx ssh.Context, password string) bool {
			return handlePassword(ctx, password, servConf, tr)
		},
	}
}

func handlePassword(ctx ssh.Context, password string, servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer) bool {
	// The SSH library enforces socket deadlines, but its authentication
	// context has no deadline while this callback is blocked in capture.
	captureCtx := context.Context(ctx)
	if servConf.DeadlineTimeoutSeconds > 0 {
		var cancel context.CancelFunc
		captureCtx, cancel = context.WithTimeout(ctx, time.Duration(servConf.DeadlineTimeoutSeconds)*time.Second)
		defer cancel()
	}
	tr = tracer.WithContext(captureCtx, tr)
	host, port, _ := net.SplitHostPort(ctx.RemoteAddr().String())

	tr.TraceEvent(tracer.Event{
		Msg:         "New SSH Login Attempt",
		Protocol:    tracer.SSH.String(),
		Status:      tracer.Stateless.String(),
		User:        ctx.User(),
		Password:    password,
		Client:      ctx.ClientVersion(),
		RemoteAddr:  ctx.RemoteAddr().String(),
		SourceIp:    host,
		SourcePort:  port,
		ID:          uuid.New().String(),
		Description: servConf.Description,
	})
	matched, err := regexp.MatchString(servConf.PasswordRegex, password)
	if err != nil {
		log.Errorf("error matching password regex: %s", err.Error())
		return false
	}
	return matched
}

// StopAll shuts down every live and draining server in parallel. Sessions may
// end on their own until ctx is done; servers still busy then are closed.
// Reaching the deadline is not an error.
func (sshStrategy *SSHStrategy) StopAll(ctx context.Context) error {
	if sshStrategy.Sessions != nil {
		sshStrategy.Sessions.Close()
	}
	sshStrategy.cleanerOnce = sync.Once{}

	sshStrategy.serversMu.Lock()
	servers := make(map[*ssh.Server]<-chan struct{}, len(sshStrategy.servers)+len(sshStrategy.draining))
	for address, server := range sshStrategy.servers {
		servers[server] = sshStrategy.serverReady[address]
	}
	for server := range sshStrategy.draining {
		servers[server] = nil
	}
	sshStrategy.servers = nil
	sshStrategy.serverReady = nil
	sshStrategy.listeners = nil
	sshStrategy.serversMu.Unlock()

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for server, ready := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			waitForSSHServer(ready)
			if err := shutdownOrClose(ctx, server); err != nil {
				log.Errorf("error shutting down SSH server: %s", err.Error())
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(errs) > 0 {
		return fmt.Errorf("ssh stop errors: %w", errors.Join(errs...))
	}
	return nil
}

// shutdownOrClose shuts server down gracefully until ctx is done, then
// force-closes the sessions left. A listener that is already closed is not
// an error.
func shutdownOrClose(ctx context.Context, server *ssh.Server) error {
	err := server.Shutdown(ctx)
	if err != nil && errors.Is(err, ctx.Err()) {
		// Shutdown already closed the listeners, so Close only closes the
		// remaining connections and cannot fail.
		server.Close()
		return nil
	}
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// Stop closes the service's listener and forgets the server. Open sessions
// keep running: the server drains in the background until they end, or
// until StopAll force-closes it.
func (sshStrategy *SSHStrategy) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	sshStrategy.serversMu.Lock()
	server, ok := sshStrategy.servers[servConf.Address]
	if !ok {
		sshStrategy.serversMu.Unlock()
		return nil
	}
	ready := sshStrategy.serverReady[servConf.Address]
	ln := sshStrategy.listeners[servConf.Address]
	delete(sshStrategy.servers, servConf.Address)
	delete(sshStrategy.serverReady, servConf.Address)
	delete(sshStrategy.listeners, servConf.Address)
	if sshStrategy.draining == nil {
		sshStrategy.draining = make(map[*ssh.Server]struct{})
	}
	sshStrategy.draining[server] = struct{}{}
	sshStrategy.serversMu.Unlock()

	// Serve must track the listener before Shutdown runs, or Shutdown would
	// not stop it.
	waitForSSHServer(ready)
	err := ln.Close()
	go func() {
		server.Shutdown(context.Background())
		sshStrategy.serversMu.Lock()
		delete(sshStrategy.draining, server)
		sshStrategy.serversMu.Unlock()
	}()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	if err != nil {
		log.Errorf("error closing SSH listener on %s: %s", servConf.Address, err.Error())
	}
	return err
}

func waitForSSHServer(ready <-chan struct{}) {
	if ready != nil {
		<-ready
	}
}

func buildPrompt(user string, serverName string) string {
	return fmt.Sprintf("%s@%s:~$ ", user, serverName)
}
