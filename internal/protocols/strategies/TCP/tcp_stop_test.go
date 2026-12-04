package TCP

import (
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

func stopTestConfig(addr, banner string) parser.BeelzebubServiceConfiguration {
	return parser.BeelzebubServiceConfiguration{
		Address:                addr,
		Banner:                 banner,
		DeadlineTimeoutSeconds: 30,
		Commands:               nonMatching,
	}
}

// dialBanner opens a client conn and reads the banner, which proves the
// server is handling the connection.
func dialBanner(t *testing.T, addr, banner string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	got := make([]byte, len(banner)+1)
	_, err = io.ReadFull(conn, got)
	require.NoError(t, err)
	require.Equal(t, banner+"\n", string(got))
	require.NoError(t, conn.SetReadDeadline(time.Time{}))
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
	_, err := conn.Read(make([]byte, 1))
	require.Error(t, err)
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "connection should be closed, read timed out instead")
}

func TestTCP_StopThenInitSameAddress_withOpenSession(t *testing.T) {
	addr := reservedAddr(t)
	s := &TCPStrategy{}
	require.NoError(t, s.Init(stopTestConfig(addr, "old"), &mockTracer{}))
	oldConn := dialBanner(t, addr, "old")

	start := time.Now()
	require.NoError(t, s.Stop(stopTestConfig(addr, "old")))
	assert.Less(t, time.Since(start), 200*time.Millisecond, "Stop must not wait for open sessions")

	start = time.Now()
	require.NoError(t, s.Init(stopTestConfig(addr, "new"), &mockTracer{}))
	assert.Less(t, time.Since(start), 200*time.Millisecond)

	newConn := dialBanner(t, addr, "new")
	assertConnOpen(t, oldConn)

	oldConn.Close()
	newConn.Close()
	require.NoError(t, s.StopAll(context.Background()))
}

func TestTCP_StopAll_forceClosesAtDeadline(t *testing.T) {
	s := &TCPStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "hi"), &mockTracer{}))
	conn := dialBanner(t, listenerAddr(t, s), "hi")

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx), "a forced close at the deadline is not an error")
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed, 150*time.Millisecond)
	assert.Less(t, elapsed, 400*time.Millisecond)
	assertConnClosed(t, conn)
}

func TestTCP_StopAll_returnsEarlyWhenSessionEnds(t *testing.T) {
	s := &TCPStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "hi"), &mockTracer{}))
	conn := dialBanner(t, listenerAddr(t, s), "hi")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	timer := time.AfterFunc(50*time.Millisecond, func() { conn.Close() })
	defer timer.Stop()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestTCP_StopAll_noSessionsImmediate(t *testing.T) {
	s := &TCPStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "hi"), &mockTracer{}))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 100*time.Millisecond)
}

func TestTCP_StopAll_forceClosesDrainingSession(t *testing.T) {
	s := &TCPStrategy{}
	cfg := stopTestConfig("127.0.0.1:0", "hi")
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	conn := dialBanner(t, listenerAddr(t, s), "hi")
	require.NoError(t, s.Stop(cfg))

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	require.NoError(t, s.StopAll(ctx))
	assertConnClosed(t, conn)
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

func TestTCP_StopAll_doesNotWaitForStuckHandlerPastDeadline(t *testing.T) {
	p := &blockingCmdPlugin{
		name:    "tcp-blocking-" + t.Name(),
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	plugin.Register(p)
	t.Cleanup(func() { close(p.release) })

	cfg := stopTestConfig("127.0.0.1:0", "hi")
	cfg.Commands = []parser.Command{{Regex: regexp.MustCompile(`(?s).*`), Plugin: p.name}}
	s := &TCPStrategy{}
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	conn := dialBanner(t, listenerAddr(t, s), "hi")
	_, err := conn.Write([]byte("hello"))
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
	assertConnClosed(t, conn)
}
