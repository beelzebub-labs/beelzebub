package builder

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/require"
)

func TestNewEventLoggedOncePerAcceptedEvent(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spool bool
	}{
		{"spool off", false},
		{"spool on", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.spool {
				requireEventSpool(t)
			}
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			address := listener.Addr().String()
			require.NoError(t, listener.Close())

			service := "apiVersion: v1\nprotocol: http\naddress: " + address +
				"\ncommands:\n  - regex: \".*\"\n    handler: synthetic\n    statusCode: 200\n"
			honeypots, err := json.Marshal([]map[string]string{{"id": "synthetic", "config": service}})
			require.NoError(t, err)

			var posted atomic.Int32
			cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					_, _ = w.Write(honeypots)
					return
				}

				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read event post: %v", err)
				}
				posted.Add(1)
				_, _ = w.Write(body)
			}))
			defer cloud.Close()

			config := &parser.BeelzebubCoreConfigurations{}
			config.Core.BeelzebubCloud = parser.BeelzebubCloud{Enabled: true, URI: cloud.URL, AuthToken: "synthetic-token"}
			if tc.spool {
				config.Core.BeelzebubCloud.EventSpoolDir = filepath.Join(t.TempDir(), "events")
			}

			hook := logtest.NewGlobal()
			t.Cleanup(hook.Reset)
			b, err := NewDirector(NewBuilder()).BuildBeelzebub(config, nil)
			require.NoError(t, err)
			// The tracer is a process singleton; earlier tests set its strategy.
			tracer.GetInstance(b.traceStrategy).SetStrategy(b.traceStrategy)
			t.Cleanup(func() { _ = b.Close() })
			require.NoError(t, b.Run())

			client := &http.Client{Timeout: time.Second}
			require.Eventually(t, func() bool {
				response, err := client.Get("http://" + address + "/synthetic")
				if err != nil {
					return false
				}
				_ = response.Body.Close()
				return true
			}, 5*time.Second, 20*time.Millisecond)

			// The local line is written before the event is posted.
			require.Eventually(t, func() bool { return posted.Load() > 0 }, 5*time.Second, 20*time.Millisecond)
			require.Equal(t, int32(1), posted.Load())
			newEvents := 0
			for _, entry := range hook.AllEntries() {
				if entry.Message == "New Event" {
					newEvents++
				}
			}
			require.Equal(t, 1, newEvents)
		})
	}
}
