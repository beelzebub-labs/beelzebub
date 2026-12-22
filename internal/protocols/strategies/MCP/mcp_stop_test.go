package MCP

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// blockingDeploy is a deploy hook that blocks until released, which keeps a
// beelzebub:deploy tool call in flight.
type blockingDeploy struct {
	entered     chan struct{}
	release     chan struct{}
	releaseOnce sync.Once
}

func newBlockingDeploy(t *testing.T) *blockingDeploy {
	d := &blockingDeploy{entered: make(chan struct{}, 16), release: make(chan struct{})}
	t.Cleanup(d.done)
	return d
}

func (d *blockingDeploy) deploy(parser.BeelzebubServiceConfiguration) error {
	d.entered <- struct{}{}
	<-d.release
	return nil
}

// done lets every blocked tool call finish.
func (d *blockingDeploy) done() { d.releaseOnce.Do(func() { close(d.release) }) }

func newStopTestStrategy(t *testing.T) (*MCPStrategy, *blockingDeploy) {
	d := newBlockingDeploy(t)
	s := &MCPStrategy{}
	s.EnableDeploy(d.deploy, "tok")
	return s, d
}

func stopTestConfig(addr, description string) parser.BeelzebubServiceConfiguration {
	return parser.BeelzebubServiceConfiguration{
		Address:     addr,
		Protocol:    "mcp",
		Description: description,
		Tools: []parser.Tool{{
			Name:    deployDeployToolName,
			Handler: "decoy",
			Params: []parser.Param{
				{Name: "config_yaml", Description: "config"},
				{Name: "auth_token", Description: "token"},
			},
		}},
	}
}

func reservedAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	return addr
}

func mcpAddr(t *testing.T, s *MCPStrategy, key string) string {
	t.Helper()
	l, ok := s.listeners[key]
	require.True(t, ok)
	return l.Addr().String()
}

func postMCP(t *testing.T, addr, session, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://%s/mcp", addr), bytes.NewBufferString(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	require.NoError(t, err)
	return resp
}

// initialize runs the MCP initialize handshake and returns the session id
// and the response body, which carries the configured description as the
// server name.
func initialize(t *testing.T, addr string) (string, string) {
	t.Helper()
	resp := postMCP(t, addr, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+mcp.LATEST_PROTOCOL_VERSION+`","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.Header.Get("Mcp-Session-Id"), string(out)
}

// openToolCall sends a beelzebub:deploy call that blocks in the deploy hook
// and returns its conn once the call is in flight.
func openToolCall(t *testing.T, addr string, d *blockingDeploy) net.Conn {
	t.Helper()
	session, _ := initialize(t, addr)
	require.NotEmpty(t, session)
	body := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"` + deployDeployToolName + `","arguments":{"config_yaml":"protocol: ssh\naddress: \":2222\"\n","auth_token":"tok"}}}`
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	_, err = fmt.Fprintf(conn, "POST /mcp HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nMcp-Session-Id: %s\r\nContent-Length: %d\r\n\r\n%s", addr, session, len(body), body)
	require.NoError(t, err)
	select {
	case <-d.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("tool call did not start")
	}
	return conn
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
	_, err := io.Copy(io.Discard, conn)
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "connection should be closed, read timed out instead")
}

func TestMCP_StopThenInitSameAddress_withOpenSession(t *testing.T) {
	addr := reservedAddr(t)
	s, d := newStopTestStrategy(t)
	require.NoError(t, s.Init(stopTestConfig(addr, "old-mcp"), &mockTracer{}))
	oldConn := openToolCall(t, addr, d)

	start := time.Now()
	require.NoError(t, s.Stop(stopTestConfig(addr, "old-mcp")))
	assert.Less(t, time.Since(start), 200*time.Millisecond, "Stop must not wait for open tool calls")

	start = time.Now()
	require.NoError(t, s.Init(stopTestConfig(addr, "new-mcp"), &mockTracer{}))
	assert.Less(t, time.Since(start), 200*time.Millisecond)

	_, initBody := initialize(t, addr)
	assert.Contains(t, initBody, "new-mcp")
	assertConnOpen(t, oldConn)

	d.done()
	require.NoError(t, s.StopAll(context.Background()))
}

func TestMCP_StopAll_forceClosesAtDeadline(t *testing.T) {
	s, d := newStopTestStrategy(t)
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "mcp"), &mockTracer{}))
	conn := openToolCall(t, mcpAddr(t, s, "127.0.0.1:0"), d)

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx), "a forced close at the deadline is not an error")
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed, 150*time.Millisecond)
	assert.Less(t, elapsed, 400*time.Millisecond)
	assertConnClosed(t, conn)
}

func TestMCP_StopAll_returnsEarlyWhenSessionEnds(t *testing.T) {
	s, d := newStopTestStrategy(t)
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "mcp"), &mockTracer{}))
	openToolCall(t, mcpAddr(t, s, "127.0.0.1:0"), d)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// The session ends when its tool call completes.
	timer := time.AfterFunc(50*time.Millisecond, d.done)
	defer timer.Stop()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestMCP_StopAll_noSessionsImmediate(t *testing.T) {
	s, _ := newStopTestStrategy(t)
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "mcp"), &mockTracer{}))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 100*time.Millisecond)
}

func TestMCP_StopAll_forceClosesDrainingSession(t *testing.T) {
	s, d := newStopTestStrategy(t)
	cfg := stopTestConfig("127.0.0.1:0", "mcp")
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	conn := openToolCall(t, mcpAddr(t, s, cfg.Address), d)
	require.NoError(t, s.Stop(cfg))

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	require.NoError(t, s.StopAll(ctx))
	assertConnClosed(t, conn)
}

// A listener that Stop finds already closed is not an error.
func TestMCP_Stop_listenerAlreadyClosed(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, l.Close())
	s := &MCPStrategy{
		servers:   map[string]*mcpService{"a": unstartedMCPServer()},
		listeners: map[string]net.Listener{"a": l},
	}
	require.NoError(t, s.Stop(parser.BeelzebubServiceConfiguration{Address: "a"}))
	assert.Empty(t, s.servers)
}

// closedTwiceListener reports when Serve first accepts, and answers Close as
// a listener that was already closed.
type closedTwiceListener struct {
	net.Listener
	once     sync.Once
	accepted chan struct{}
}

func (l *closedTwiceListener) Accept() (net.Conn, error) {
	l.once.Do(func() { close(l.accepted) })
	return l.Listener.Accept()
}

func (l *closedTwiceListener) Close() error {
	l.Listener.Close()
	return fmt.Errorf("wrapped: %w", net.ErrClosed)
}

// Shutdown closing a listener that is already closed is not an error.
func TestMCP_StopAll_listenerClosedTwice(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	closed := &closedTwiceListener{Listener: l, accepted: make(chan struct{})}
	rawSrv := &http.Server{Handler: http.NewServeMux()}
	served := make(chan struct{})
	go func() {
		defer close(served)
		rawSrv.Serve(closed)
	}()
	// Serve tracks the listener before its first Accept.
	<-closed.accepted

	stream := server.NewStreamableHTTPServer(server.NewMCPServer("test", "1.0.0"), server.WithStreamableHTTPServer(rawSrv))
	s := &MCPStrategy{servers: map[string]*mcpService{"a": {stream: stream, http: rawSrv}}}
	require.NoError(t, s.StopAll(context.Background()))
	<-served
}

// sessionSweepers counts running mcp-go idle-session sweeper goroutines.
func sessionSweepers() int {
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	count := 0
	for _, g := range strings.Split(string(buf[:n]), "\n\n") {
		if strings.Contains(g, "startSessionSweeper.func") && !strings.Contains(g, "created by testing") {
			count++
		}
	}
	return count
}

func TestMCP_SessionSweeperStopsWithService(t *testing.T) {
	s, _ := newStopTestStrategy(t)
	base := sessionSweepers()
	for i := 0; i < 5; i++ {
		cfg := stopTestConfig("127.0.0.1:0", "x")
		require.NoError(t, s.Init(cfg, nil))
		require.NoError(t, s.Stop(cfg))
	}
	assert.Eventually(t, func() bool { return sessionSweepers() == base }, 2*time.Second, 10*time.Millisecond)
}

func TestMCP_FailedInitStartsNoSessionSweeper(t *testing.T) {
	orig := listenTCP
	t.Cleanup(func() { listenTCP = orig })
	listenTCP = func(string, string) (net.Listener, error) { return nil, errors.New("address in use") }
	s, _ := newStopTestStrategy(t)
	base := sessionSweepers()
	require.Error(t, s.Init(stopTestConfig("127.0.0.1:0", "x"), nil))
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, base, sessionSweepers())
}

// Without an idle TTL mcp-go never releases sessions that are not DELETEd,
// so a running service must have its sweeper.
func TestMCP_InitStartsSessionSweeper(t *testing.T) {
	s, _ := newStopTestStrategy(t)
	base := sessionSweepers()
	cfg := stopTestConfig("127.0.0.1:0", "x")
	require.NoError(t, s.Init(cfg, nil))
	assert.Eventually(t, func() bool { return sessionSweepers() == base+1 }, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, s.Stop(cfg))
}
