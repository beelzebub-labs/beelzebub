package TELNET

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"

	"github.com/beelzebub-labs/beelzebub/v3/internal/historystore"
	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/plugins"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"
)

const (
	IAC               = 255
	DO                = 253
	DONT              = 254
	WILL              = 251
	WONT              = 252
	SB                = 250
	SE                = 240
	ECHO              = 1
	SUPPRESS_GO_AHEAD = 3
)

type TelnetStrategy struct {
	Sessions  *historystore.HistoryStore
	listeners map[string]net.Listener
	// listenerWgs tracks each accept loop only, not its connections.
	listenerWgs map[string]*sync.WaitGroup
	cleanerOnce sync.Once

	activeMu    sync.Mutex
	activeConns map[net.Conn]struct{}
	// handlers tracks the connection handlers started since the last
	// StopAll. Each StopAll takes it and the next Init starts a new one, so
	// a handler StopAll left behind never shares a WaitGroup with new ones.
	handlers *sync.WaitGroup
}

// handlerGrace bounds how long StopAll waits for handlers once their
// connections were force-closed at the deadline. A handler stuck in a call
// that ignores ctx (e.g. an LLM plugin without a timeout) is left behind, so
// shutdown stays well under Docker's 10 s SIGKILL.
const handlerGrace = 100 * time.Millisecond

var listenTCP = net.Listen

func (telnetStrategy *TelnetStrategy) Init(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer) error {
	if oldListener, ok := telnetStrategy.listeners[servConf.Address]; ok {
		oldListener.Close()
		if oldWg, ok := telnetStrategy.listenerWgs[servConf.Address]; ok {
			oldWg.Wait()
			delete(telnetStrategy.listenerWgs, servConf.Address)
		}
	}

	if telnetStrategy.Sessions == nil {
		telnetStrategy.Sessions = historystore.NewHistoryStore()
	}
	telnetStrategy.cleanerOnce.Do(func() {
		go telnetStrategy.Sessions.HistoryCleaner()
	})

	listener, err := listenTCP("tcp", servConf.Address)
	if err != nil {
		return err
	}

	if telnetStrategy.listeners == nil {
		telnetStrategy.listeners = make(map[string]net.Listener)
	}
	if telnetStrategy.listenerWgs == nil {
		telnetStrategy.listenerWgs = make(map[string]*sync.WaitGroup)
	}
	telnetStrategy.listeners[servConf.Address] = listener
	if telnetStrategy.handlers == nil {
		telnetStrategy.handlers = &sync.WaitGroup{}
	}
	handlers := telnetStrategy.handlers

	listenerWg := &sync.WaitGroup{}
	listenerWg.Add(1)
	telnetStrategy.listenerWgs[servConf.Address] = listenerWg
	go func() {
		defer listenerWg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				log.Errorf("error accepting TELNET connection: %s", err.Error())
				continue
			}

			conn.SetDeadline(time.Now().Add(time.Duration(servConf.DeadlineTimeoutSeconds) * time.Second))

			telnetStrategy.activeMu.Lock()
			if telnetStrategy.activeConns == nil {
				telnetStrategy.activeConns = make(map[net.Conn]struct{})
			}
			telnetStrategy.activeConns[conn] = struct{}{}
			handlers.Add(1)
			telnetStrategy.activeMu.Unlock()
			go func(c net.Conn) {
				defer handlers.Done()
				defer func() {
					telnetStrategy.activeMu.Lock()
					delete(telnetStrategy.activeConns, c)
					telnetStrategy.activeMu.Unlock()
				}()
				defer func() {
					if r := recover(); r != nil {
						log.Errorf("panic in TELNET handler: %v", r)
					}
				}()
				handleTelnetConnection(c, servConf, tr, telnetStrategy)
			}(conn)
		}
	}()

	return nil
}

// StopAll closes every listener, lets active connections end on their own
// until ctx is done, then closes the ones left and waits at most handlerGrace
// for their handlers. Reaching the deadline is not an error.
func (telnetStrategy *TelnetStrategy) StopAll(ctx context.Context) error {
	if telnetStrategy.Sessions != nil {
		telnetStrategy.Sessions.Close()
	}
	telnetStrategy.cleanerOnce = sync.Once{}

	var errs []error
	for _, listener := range telnetStrategy.listeners {
		if err := listener.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	for _, listenerWg := range telnetStrategy.listenerWgs {
		listenerWg.Wait()
	}
	telnetStrategy.listeners = nil
	telnetStrategy.listenerWgs = nil

	// Accept loops are done, so no handler can be added while we wait.
	handlers := telnetStrategy.handlers
	if handlers == nil {
		handlers = &sync.WaitGroup{}
	}
	telnetStrategy.handlers = nil
	handlersDone := make(chan struct{})
	go func() {
		handlers.Wait()
		close(handlersDone)
	}()
	select {
	case <-handlersDone:
	case <-ctx.Done():
		errs = append(errs, telnetStrategy.closeActiveConns()...)
		waitHandlers(handlersDone)
	}
	if len(errs) > 0 {
		return fmt.Errorf("telnet stop errors: %w", errors.Join(errs...))
	}
	return nil
}

// waitHandlers waits at most handlerGrace for handlersDone. A handler still
// running after that is left behind: it only touches its own (closed)
// connection and the locked history store, so returning does not race with
// it.
func waitHandlers(handlersDone <-chan struct{}) {
	timer := time.NewTimer(handlerGrace)
	defer timer.Stop()
	select {
	case <-handlersDone:
	case <-timer.C:
		log.Warnf("TELNET handlers still running %s after the shutdown deadline, not waiting for them", handlerGrace)
	}
}

// closeActiveConns closes every connection still being handled.
func (telnetStrategy *TelnetStrategy) closeActiveConns() []error {
	telnetStrategy.activeMu.Lock()
	connections := make([]net.Conn, 0, len(telnetStrategy.activeConns))
	for conn := range telnetStrategy.activeConns {
		connections = append(connections, conn)
	}
	telnetStrategy.activeMu.Unlock()
	var errs []error
	for _, conn := range connections {
		if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			errs = append(errs, err)
		}
	}
	return errs
}

func (telnetStrategy *TelnetStrategy) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	listener, ok := telnetStrategy.listeners[servConf.Address]
	if !ok {
		return nil
	}
	// Forget the service even when closing fails, so a later Init can
	// take its place.
	err := listener.Close()
	listenerWg := telnetStrategy.listenerWgs[servConf.Address]
	delete(telnetStrategy.listeners, servConf.Address)
	delete(telnetStrategy.listenerWgs, servConf.Address)
	if err != nil {
		// The accept loop may still be running on a listener that failed
		// to close, so do not wait for it.
		return err
	}
	if listenerWg != nil {
		listenerWg.Wait()
	}
	return nil
}

func handleTelnetConnection(conn net.Conn, servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer, telnetStrategy *TelnetStrategy) {
	defer conn.Close()
	ctx := context.Background()
	if servConf.DeadlineTimeoutSeconds > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(servConf.DeadlineTimeoutSeconds)*time.Second)
		defer cancel()
	}
	tr = tracer.WithContext(ctx, tr)

	host, port, _ := net.SplitHostPort(conn.RemoteAddr().String())

	negotiateTelnet(conn)
	// Negotiation clears its temporary read deadline. Restore the connection
	// lifetime so an idle read can finish and persist the session-end event.
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			log.Debugf("set TELNET connection deadline failed: %v", err)
			return
		}
	}

	_, err := conn.Write([]byte("\r\nlogin: "))
	if err != nil {
		return
	}

	username, err := readLine(conn)
	if err != nil {
		return
	}
	username = strings.TrimSpace(username)

	_, err = conn.Write([]byte{IAC, WILL, ECHO})
	if err != nil {
		return
	}
	_, err = conn.Write([]byte("Password: "))
	if err != nil {
		return
	}

	password, err := readLine(conn)
	if err != nil {
		return
	}
	password = strings.TrimSpace(password)

	_, err = conn.Write([]byte{IAC, WONT, ECHO, '\r', '\n'})
	if err != nil {
		return
	}

	tr.TraceEvent(tracer.Event{
		Msg:         "New TELNET Login Attempt",
		Protocol:    tracer.TELNET.String(),
		Status:      tracer.Stateless.String(),
		User:        username,
		Password:    password,
		RemoteAddr:  conn.RemoteAddr().String(),
		SourceIp:    host,
		SourcePort:  port,
		ID:          uuid.New().String(),
		Description: servConf.Description,
	})

	matched, err := regexp.MatchString(servConf.PasswordRegex, password)
	if err != nil {
		log.Errorf("error regex: %s, %s", servConf.PasswordRegex, err.Error())
		conn.Write([]byte("Login incorrect\r\n"))
		return
	}

	if !matched {
		conn.Write([]byte("Login incorrect\r\n"))
		return
	}

	uuidSession := uuid.New()
	sessionKey := "TELNET" + host + username

	tr.TraceEvent(tracer.Event{
		Msg:         "New TELNET Terminal Session",
		Protocol:    tracer.TELNET.String(),
		RemoteAddr:  conn.RemoteAddr().String(),
		SourceIp:    host,
		SourcePort:  port,
		Status:      tracer.Start.String(),
		ID:          uuidSession.String(),
		User:        username,
		Description: servConf.Description,
	})

	var histories []plugins.Message
	if telnetStrategy.Sessions.HasKey(sessionKey) {
		histories = telnetStrategy.Sessions.Query(sessionKey)
	}

	for {
		prompt := buildPrompt(username, servConf.ServerName)
		_, err := conn.Write([]byte(prompt))
		if err != nil {
			break
		}

		commandInput, err := readLine(conn)
		if err != nil {
			break
		}
		commandInput = strings.TrimSpace(commandInput)

		if commandInput == "exit" {
			break
		}

		matched := false
		for _, command := range servConf.Commands {
			if command.Regex.MatchString(commandInput) {
				matched = true
				commandOutput := command.Handler
				handlerName := command.Name
				if handlerName == "" {
					handlerName = "configured_regex"
				}

				if command.Plugin != "" {
					if cp, ok := plugin.GetCommand(command.Plugin); ok {
						output, err := cp.Execute(context.Background(), plugin.CommandRequest{
							Command:  commandInput,
							ClientIP: host,
							Protocol: "telnet",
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
				telnetStrategy.Sessions.Append(sessionKey, newEntries...)
				histories = append(histories, newEntries...)

				_, err := conn.Write([]byte(commandOutput + "\r\n"))
				if err != nil {
					break
				}

				tr.TraceEvent(tracer.Event{
					Msg:           "TELNET Terminal Session Interaction",
					RemoteAddr:    conn.RemoteAddr().String(),
					SourceIp:      host,
					SourcePort:    port,
					Status:        tracer.Interaction.String(),
					Command:       commandInput,
					CommandOutput: commandOutput,
					ID:            uuidSession.String(),
					Protocol:      tracer.TELNET.String(),
					User:          username,
					Description:   servConf.Description,
					Handler:       handlerName,
				})

				break
			}
		}

		if !matched {
			commandOutput := "command not found"
			_, err := conn.Write([]byte(commandOutput + "\r\n"))
			if err != nil {
				break
			}

			tr.TraceEvent(tracer.Event{
				Msg:           "TELNET Terminal Session Interaction",
				RemoteAddr:    conn.RemoteAddr().String(),
				SourceIp:      host,
				SourcePort:    port,
				Status:        tracer.Interaction.String(),
				Command:       commandInput,
				CommandOutput: commandOutput,
				ID:            uuidSession.String(),
				Protocol:      tracer.TELNET.String(),
				User:          username,
				Description:   servConf.Description,
				Handler:       "not_found",
			})
		}
	}

	tracer.TraceFinalEvent(ctx, tr, tracer.Event{
		Msg:      "End TELNET Session",
		Status:   tracer.End.String(),
		ID:       uuidSession.String(),
		Protocol: tracer.TELNET.String(),
	})
}

func negotiateTelnet(conn net.Conn) {
	buf := make([]byte, 256)
	conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	conn.Read(buf)
	conn.SetReadDeadline(time.Time{})
}

func readLine(conn net.Conn) (string, error) {
	var line []byte
	buf := make([]byte, 1)

	for {
		_, err := conn.Read(buf)
		if err != nil {
			return "", err
		}

		b := buf[0]

		if b == IAC {
			if _, err := conn.Read(buf); err != nil {
				return "", err
			}
			cmd := buf[0]
			if cmd == SB {
				for {
					if _, err := conn.Read(buf); err != nil {
						return "", err
					}
					if buf[0] == IAC {
						if _, err := conn.Read(buf); err != nil {
							return "", err
						}
						if buf[0] == SE {
							break
						}
					}
				}
			} else if cmd == WILL || cmd == WONT || cmd == DO || cmd == DONT {
				conn.Read(buf)
			}
			continue
		}

		if b == '\n' {
			break
		}

		if b >= 32 && b <= 126 || b == '\t' {
			line = append(line, b)
		}
	}

	return string(line), nil
}

func buildPrompt(user string, serverName string) string {
	return fmt.Sprintf("%s@%s:~$ ", user, serverName)
}
