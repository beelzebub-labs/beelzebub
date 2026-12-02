package MCP

import (
	"errors"
	"net"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// acceptErrorListener fails every Accept with a permanent, non-closed error.
type acceptErrorListener struct {
	net.Listener
}

func (l *acceptErrorListener) Accept() (net.Conn, error) {
	return nil, errors.New("accept failure")
}

func unstartedMCPServer() *server.StreamableHTTPServer {
	return server.NewStreamableHTTPServer(server.NewMCPServer("test", "1.0.0"))
}

func TestMCPStrategy_Init_ClosesOldListenerWithError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	old := &failOnCloseListener{Listener: l, closeErr: errors.New("old close error")}
	wait := expectLog(t, "error closing old MCP listener")

	strategy := &MCPStrategy{listeners: map[string]net.Listener{addr: old}}
	require.NoError(t, strategy.Init(parser.BeelzebubServiceConfiguration{Address: addr, Protocol: "mcp"}, &mockTracer{}))
	wait()
	require.NoError(t, strategy.StopAll())
}

func TestMCPStrategy_Init_ServeErrorIsLogged(t *testing.T) {
	orig := listenTCP
	t.Cleanup(func() { listenTCP = orig })
	listenTCP = func(network, address string) (net.Listener, error) {
		l, err := orig(network, address)
		if err != nil {
			return nil, err
		}
		return &acceptErrorListener{Listener: l}, nil
	}
	wait := expectLog(t, "Failed to start MCP server")

	strategy := &MCPStrategy{}
	require.NoError(t, strategy.Init(parser.BeelzebubServiceConfiguration{Address: "127.0.0.1:0", Protocol: "mcp"}, &mockTracer{}))
	wait()
	require.NoError(t, strategy.StopAll())
}

func TestMCPStrategy_StopAll_ListenerCloseError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	strategy := &MCPStrategy{
		servers:   map[string]*server.StreamableHTTPServer{"a": unstartedMCPServer()},
		listeners: map[string]net.Listener{"a": &failOnCloseListener{Listener: l, closeErr: errors.New("close error")}},
	}
	err = strategy.StopAll()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "close error")
	assert.Nil(t, strategy.servers)
}

func TestMCPStrategy_Stop_ListenerCloseError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	strategy := &MCPStrategy{
		servers:   map[string]*server.StreamableHTTPServer{"a": unstartedMCPServer()},
		listeners: map[string]net.Listener{"a": &failOnCloseListener{Listener: l, closeErr: errors.New("close error")}},
	}
	err = strategy.Stop(parser.BeelzebubServiceConfiguration{Address: "a"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "close error")
	assert.Len(t, strategy.servers, 1, "a failed stop keeps the server tracked")
}
