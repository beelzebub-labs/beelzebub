package HTTP

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var blockingPluginSeq atomic.Int64

// blockingHTTPPlugin answers a request only once the request's context is
// done, which happens when either side closes the conn.
type blockingHTTPPlugin struct {
	name    string
	entered chan struct{}
}

func (p *blockingHTTPPlugin) Metadata() plugin.Metadata {
	return plugin.Metadata{Name: p.name}
}

func (p *blockingHTTPPlugin) HandleHTTP(r *http.Request) plugin.HTTPResponse {
	p.entered <- struct{}{}
	<-r.Context().Done()
	return plugin.HTTPResponse{StatusCode: http.StatusOK}
}

// newBlockingPlugin registers a blocking plugin under a fresh name.
func newBlockingPlugin() *blockingHTTPPlugin {
	p := &blockingHTTPPlugin{
		name:    fmt.Sprintf("http-test-block-%d", blockingPluginSeq.Add(1)),
		entered: make(chan struct{}, 16),
	}
	plugin.Register(p)
	return p
}

func stopTestConfig(addr, body string, blocker *blockingHTTPPlugin) parser.BeelzebubServiceConfiguration {
	return parser.BeelzebubServiceConfiguration{
		Address: addr,
		Commands: []parser.Command{
			{Regex: regexp.MustCompile(`^/block$`), Plugin: blocker.name},
			{Regex: regexp.MustCompile(`^/$`), Handler: body, StatusCode: 200},
		},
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

func httpAddr(t *testing.T, s *HTTPStrategy, key string) string {
	t.Helper()
	l, ok := s.listeners[key]
	require.True(t, ok)
	return l.Addr().String()
}

// openRequest sends a request whose handler blocks until the conn closes,
// and returns once the handler is running.
func openRequest(t *testing.T, addr string, blocker *blockingHTTPPlugin) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	_, err = io.WriteString(conn, "GET /block HTTP/1.1\r\nHost: test\r\n\r\n")
	require.NoError(t, err)
	select {
	case <-blocker.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not start")
	}
	return conn
}

func getBody(t *testing.T, addr string) string {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://%s/", addr))
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(body)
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

func TestHTTP_StopThenInitSameAddress_withOpenSession(t *testing.T) {
	blocker := newBlockingPlugin()
	addr := reservedAddr(t)
	s := &HTTPStrategy{}
	require.NoError(t, s.Init(stopTestConfig(addr, "old", blocker), &mockTracer{}))
	oldConn := openRequest(t, addr, blocker)

	start := time.Now()
	require.NoError(t, s.Stop(stopTestConfig(addr, "old", blocker)))
	assert.Less(t, time.Since(start), 200*time.Millisecond, "Stop must not wait for open requests")

	start = time.Now()
	require.NoError(t, s.Init(stopTestConfig(addr, "new", blocker), &mockTracer{}))
	assert.Less(t, time.Since(start), 200*time.Millisecond)

	assert.Equal(t, "new", getBody(t, addr))
	assertConnOpen(t, oldConn)

	oldConn.Close()
	require.NoError(t, s.StopAll(context.Background()))
}

func TestHTTP_StopAll_forceClosesAtDeadline(t *testing.T) {
	blocker := newBlockingPlugin()
	s := &HTTPStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "ok", blocker), &mockTracer{}))
	conn := openRequest(t, httpAddr(t, s, "127.0.0.1:0"), blocker)

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx), "a forced close at the deadline is not an error")
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed, 150*time.Millisecond)
	assert.Less(t, elapsed, 400*time.Millisecond)
	assertConnClosed(t, conn)
}

func TestHTTP_StopAll_returnsEarlyWhenSessionEnds(t *testing.T) {
	blocker := newBlockingPlugin()
	s := &HTTPStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "ok", blocker), &mockTracer{}))
	conn := openRequest(t, httpAddr(t, s, "127.0.0.1:0"), blocker)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	timer := time.AfterFunc(50*time.Millisecond, func() { conn.Close() })
	defer timer.Stop()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestHTTP_StopAll_noSessionsImmediate(t *testing.T) {
	s := &HTTPStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "ok", newBlockingPlugin()), &mockTracer{}))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 100*time.Millisecond)
}

func TestHTTP_StopAll_forceClosesDrainingSession(t *testing.T) {
	blocker := newBlockingPlugin()
	s := &HTTPStrategy{}
	cfg := stopTestConfig("127.0.0.1:0", "ok", blocker)
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	conn := openRequest(t, httpAddr(t, s, cfg.Address), blocker)
	require.NoError(t, s.Stop(cfg))

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	require.NoError(t, s.StopAll(ctx))
	assertConnClosed(t, conn)
}

// A listener that Stop finds already closed is not an error.
func TestHTTP_Stop_listenerAlreadyClosed(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, l.Close())
	s := &HTTPStrategy{
		servers:   map[string]*http.Server{"a": {}},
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
func TestHTTP_StopAll_listenerClosedTwice(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	closed := &closedTwiceListener{Listener: l, accepted: make(chan struct{})}
	srv := &http.Server{Handler: http.NewServeMux()}
	served := make(chan struct{})
	go func() {
		defer close(served)
		srv.Serve(closed)
	}()
	// Serve tracks the listener before its first Accept.
	<-closed.accepted

	s := &HTTPStrategy{servers: map[string]*http.Server{"a": srv}}
	require.NoError(t, s.StopAll(context.Background()))
	<-served
}
