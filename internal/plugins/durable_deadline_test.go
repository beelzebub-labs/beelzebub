//go:build linux || darwin || freebsd

package plugins

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDurablePostHasItsOwnDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)

	directory := t.TempDir()
	d := testDelivery(t, server.URL, directory, 0, 0)
	d.postTimeout = 50 * time.Millisecond
	require.NoError(t, d.Enqueue(context.Background(), durableTestEvent()))
	paths := pendingFiles(t, directory)
	require.Len(t, paths, 1)

	start := time.Now()
	_, complete := d.deliver(paths[0])
	require.False(t, complete, "an unanswered post must keep the event queued")
	// Well before the 10 s default.
	require.Less(t, time.Since(start), 5*time.Second, "the post ignored postTimeout")
	require.Len(t, pendingFiles(t, directory), 1)
}
