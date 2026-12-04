package TELNET

import (
	"bytes"
	"context"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scriptedConn is an in-memory net.Conn: the first Read (telnet negotiation)
// times out, later Reads serve input and then io.EOF. Writes are recorded.
type scriptedConn struct {
	mu         sync.Mutex
	input      *bytes.Reader
	negotiated bool
	written    bytes.Buffer
}

func newScriptedConn(input string) *scriptedConn {
	return &scriptedConn{input: bytes.NewReader([]byte(input))}
}

func (c *scriptedConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.negotiated {
		c.negotiated = true
		return 0, os.ErrDeadlineExceeded
	}
	return c.input.Read(p)
}

func (c *scriptedConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.written.Write(p)
}

func (c *scriptedConn) output() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.written.String()
}

func (c *scriptedConn) Close() error                     { return nil }
func (c *scriptedConn) LocalAddr() net.Addr              { return telnetScriptedAddr("127.0.0.1:23") }
func (c *scriptedConn) RemoteAddr() net.Addr             { return telnetScriptedAddr("127.0.0.1:40000") }
func (c *scriptedConn) SetDeadline(time.Time) error      { return nil }
func (c *scriptedConn) SetReadDeadline(time.Time) error  { return nil }
func (c *scriptedConn) SetWriteDeadline(time.Time) error { return nil }

type panicTracer struct{}

func (panicTracer) TraceEvent(tracer.Event) { panic("tracer panic") }

func TestHandleTelnetConnection_WrongPasswordIsRejected(t *testing.T) {
	conn := newScriptedConn("user\nwrong\n")
	mt := &mockTracer{}
	handleTelnetConnection(conn, parser.BeelzebubServiceConfiguration{PasswordRegex: "^secret$"}, mt, newTelnetStrategy())

	assert.Contains(t, conn.output(), "Login incorrect")
	for _, e := range mt.events {
		assert.NotEqual(t, "New TELNET Terminal Session", e.Msg)
	}
}

func TestHandleTelnetConnection_ReadErrorEndsCommandLoop(t *testing.T) {
	conn := newScriptedConn("user\npass\n")
	mt := &mockTracer{}
	handleTelnetConnection(conn, parser.BeelzebubServiceConfiguration{PasswordRegex: ".*", ServerName: "srv"}, mt, newTelnetStrategy())

	assert.True(t, strings.HasSuffix(conn.output(), "user@srv:~$ "), "the loop must stop after the prompt when the read fails")
	require.NotEmpty(t, mt.events)
	assert.Equal(t, "End TELNET Session", mt.events[len(mt.events)-1].Msg)
}

func TestTelnetStrategy_Init_RecoversTracerPanic(t *testing.T) {
	oldListen := listenTCP
	listenTCP = func(string, string) (net.Listener, error) {
		return &telnetScriptedListener{accepted: newScriptedConn("user\npass\n")}, nil
	}
	t.Cleanup(func() { listenTCP = oldListen })
	wait := expectLog(t, "panic in TELNET handler")

	strategy := &TelnetStrategy{}
	require.NoError(t, strategy.Init(parser.BeelzebubServiceConfiguration{Address: "panic-tracer", PasswordRegex: ".*"}, panicTracer{}))
	wait()
	require.NoError(t, strategy.StopAll(context.Background()))
}
