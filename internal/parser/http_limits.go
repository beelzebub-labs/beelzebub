package parser

import "time"

// Limits applied to every HTTP-based listener (HTTP and MCP). Without them a
// client can hold a connection and its goroutine open forever by sending the
// request headers or body one byte at a time (slowloris / slow POST), or by
// never reading the response (slow read).
//
// There is deliberately no http.Server.WriteTimeout: it would also cut MCP
// GET SSE streams and slow plugin (LLM) responses. Instead each handler sets
// HTTPResponseWriteTimeout as a write deadline just before it writes.
const (
	HTTPReadHeaderTimeout    = 20 * time.Second
	HTTPReadTimeout          = 60 * time.Second
	HTTPIdleTimeout          = 60 * time.Second
	HTTPResponseWriteTimeout = 60 * time.Second
	HTTPMaxHeaderBytes       = 64 << 10
)
