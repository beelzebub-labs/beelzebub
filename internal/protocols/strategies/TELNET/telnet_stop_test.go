package TELNET

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"regexp"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// expiredCtx returns a context that is already done, so StopAll force-closes
// at once.
func expiredCtx() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// reservedAddr returns a loopback address that was free a moment ago.
func reservedAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	return addr
}

func stopTestConfig(addr string) parser.BeelzebubServiceConfiguration {
	return parser.BeelzebubServiceConfiguration{
		Address:                addr,
		DeadlineTimeoutSeconds: 30,
		PasswordRegex:          ".*",
	}
}

// dialLogin opens a client conn and reads up to the login prompt, which
// proves the server is handling the connection.
func dialLogin(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	var got []byte
	buf := make([]byte, 64)
	for !bytes.Contains(got, []byte("login: ")) {
		n, err := conn.Read(buf)
		require.NoError(t, err)
		got = append(got, buf[:n]...)
	}
	require.NoError(t, conn.SetReadDeadline(time.Time{}))
	return conn
}

func telnetListenerAddr(t *testing.T, s *TelnetStrategy, key string) string {
	t.Helper()
	l, ok := s.listeners[key]
	require.True(t, ok)
	return l.Addr().String()
}

func assertConnOpen(t *testing.T, conn net.Conn) {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(50*time.Millisecond)))
	_, err := conn.Read(make([]byte, 1))
	var netErr net.Error
	require.True(t, errors.As(err, &netErr) && netErr.Timeout(), "connection should still be open, got %v", err)
	require.NoError(t, conn.SetReadDeadline(time.Time{}))
}

func assertConnClosed(t *testing.T, conn net.Conn) {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err := conn.Read(make([]byte, 1))
	require.Error(t, err)
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "connection should be closed, read timed out instead")
}

func TestTELNET_StopThenInitSameAddress_withOpenSession(t *testing.T) {
	addr := reservedAddr(t)
	s := &TelnetStrategy{}
	require.NoError(t, s.Init(stopTestConfig(addr), &mockTracer{}))
	oldConn := dialLogin(t, addr)

	start := time.Now()
	require.NoError(t, s.Stop(stopTestConfig(addr)))
	assert.Less(t, time.Since(start), 200*time.Millisecond, "Stop must not wait for open sessions")

	start = time.Now()
	require.NoError(t, s.Init(stopTestConfig(addr), &mockTracer{}))
	assert.Less(t, time.Since(start), 200*time.Millisecond)

	newConn := dialLogin(t, addr)
	assertConnOpen(t, oldConn)

	oldConn.Close()
	newConn.Close()
	require.NoError(t, s.StopAll(context.Background()))
}

func TestTELNET_StopAll_forceClosesAtDeadline(t *testing.T) {
	s := &TelnetStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0"), &mockTracer{}))
	conn := dialLogin(t, telnetListenerAddr(t, s, "127.0.0.1:0"))

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx), "a forced close at the deadline is not an error")
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed, 150*time.Millisecond)
	assert.Less(t, elapsed, 400*time.Millisecond)
	assertConnClosed(t, conn)
}

func TestTELNET_StopAll_returnsEarlyWhenSessionEnds(t *testing.T) {
	s := &TelnetStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0"), &mockTracer{}))
	conn := dialLogin(t, telnetListenerAddr(t, s, "127.0.0.1:0"))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	timer := time.AfterFunc(50*time.Millisecond, func() { conn.Close() })
	defer timer.Stop()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestTELNET_StopAll_noSessionsImmediate(t *testing.T) {
	s := &TelnetStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0"), &mockTracer{}))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 100*time.Millisecond)
}

func TestTELNET_StopAll_forceClosesDrainingSession(t *testing.T) {
	s := &TelnetStrategy{}
	cfg := stopTestConfig("127.0.0.1:0")
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	conn := dialLogin(t, telnetListenerAddr(t, s, cfg.Address))
	require.NoError(t, s.Stop(cfg))

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	require.NoError(t, s.StopAll(ctx))
	assertConnClosed(t, conn)
}

// closeErrConn fails Close after closing the underlying conn.
type closeErrConn struct{ net.Conn }

func (c *closeErrConn) Close() error {
	c.Conn.Close()
	return errors.New("conn close failure")
}

type closeErrConnListener struct{ net.Listener }

func (l *closeErrConnListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &closeErrConn{Conn: c}, nil
}

func TestTELNET_StopAll_reportsConnCloseError(t *testing.T) {
	orig := listenTCP
	t.Cleanup(func() { listenTCP = orig })
	listenTCP = func(network, address string) (net.Listener, error) {
		l, err := orig(network, address)
		if err != nil {
			return nil, err
		}
		return &closeErrConnListener{Listener: l}, nil
	}
	s := &TelnetStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0"), &mockTracer{}))
	dialLogin(t, telnetListenerAddr(t, s, "127.0.0.1:0"))

	err := s.StopAll(expiredCtx())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "conn close failure")
}

// blockingCmdPlugin never returns until release is closed and ignores ctx,
// like an LLM call through a client without a timeout.
type blockingCmdPlugin struct {
	name    string
	entered chan struct{}
	release chan struct{}
}

func (p *blockingCmdPlugin) Metadata() plugin.Metadata { return plugin.Metadata{Name: p.name} }
func (p *blockingCmdPlugin) Execute(context.Context, plugin.CommandRequest) (string, error) {
	close(p.entered)
	<-p.release
	return "late", nil
}

func TestTELNET_StopAll_doesNotWaitForStuckHandlerPastDeadline(t *testing.T) {
	p := &blockingCmdPlugin{
		name:    "telnet-blocking-" + t.Name(),
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	plugin.Register(p)
	t.Cleanup(func() { close(p.release) })

	cfg := stopTestConfig("127.0.0.1:0")
	cfg.Commands = []parser.Command{{Regex: regexp.MustCompile(`.*`), Plugin: p.name}}
	s := &TelnetStrategy{}
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	conn := dialLogin(t, telnetListenerAddr(t, s, cfg.Address))
	_, err := conn.Write([]byte("root\npass\nls\n"))
	require.NoError(t, err)
	select {
	case <-p.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("handler never reached the plugin")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- s.StopAll(ctx) }()
	select {
	case err := <-done:
		require.NoError(t, err)
		assert.Less(t, time.Since(start), 150*time.Millisecond+handlerGrace+150*time.Millisecond)
	case <-time.After(time.Second):
		t.Fatal("StopAll waited for a handler stuck past the deadline")
	}
	// The prompts the server already sent are still buffered: read past them.
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = io.Copy(io.Discard, conn)
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "connection should be closed, read timed out instead")
}
