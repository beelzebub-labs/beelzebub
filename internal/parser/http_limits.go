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
//
// MaxHeaderBytes is left at net/http's 1 MiB default: requests with larger
// headers are answered with 431 before any handler runs, so a lower cap would
// hide oversized-header probes from the logs.
const (
	HTTPReadHeaderTimeout    = 20 * time.Second
	HTTPReadTimeout          = 60 * time.Second
	HTTPIdleTimeout          = 60 * time.Second
	HTTPResponseWriteTimeout = 60 * time.Second
)
