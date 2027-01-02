package MCP

import (
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCP_Init_setsServerLimits(t *testing.T) {
	s := &MCPStrategy{}
	cfg := parser.BeelzebubServiceConfiguration{Address: "127.0.0.1:0"}
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	t.Cleanup(func() { s.Stop(cfg) })

	srv := s.servers["127.0.0.1:0"].http
	assert.Equal(t, parser.HTTPReadHeaderTimeout, srv.ReadHeaderTimeout)
	assert.Equal(t, parser.HTTPReadTimeout, srv.ReadTimeout)
	assert.Equal(t, parser.HTTPIdleTimeout, srv.IdleTimeout)
	assert.Zero(t, srv.MaxHeaderBytes, "keep net/http's 1 MiB default so oversized headers are still logged")
	assert.Zero(t, srv.WriteTimeout, "a server WriteTimeout would cut GET SSE streams")
}
