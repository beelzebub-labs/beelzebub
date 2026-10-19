package MCP

import (
	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/mark3labs/mcp-go/server"
	log "github.com/sirupsen/logrus"
)

// initServer builds the service's MCP transport and hands it to serve on its
// own goroutine, so a test can run it without binding the configured address.
// A serve error is logged as Init logs one.
func (mcpStrategy *MCPStrategy) initServer(servConf parser.BeelzebubServiceConfiguration, tr tracer.Tracer, serve func(*server.StreamableHTTPServer) error) error {
	httpServer, _ := mcpStrategy.newServer(servConf, tr)
	go func() {
		if err := serve(httpServer); err != nil {
			log.Errorf("Failed to start MCP server on %s: %v", servConf.Address, err)
		}
	}()
	return nil
}
