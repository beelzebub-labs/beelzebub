package protocols_test

import (
	"net"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/TCP"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/TELNET"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A service that keeps failing to bind is logged as an error once, when the
// reload first tries it, and never again by the per-poll retries.
func TestServiceGroup_RetryPending_bindFailureLogsOnce(t *testing.T) {
	for _, tc := range []struct {
		protocol string
		strategy protocols.ServiceStrategy
	}{
		{"tcp", &TCP.TCPStrategy{}},
		{"telnet", &TELNET.TelnetStrategy{}},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			holder, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { _ = holder.Close() })

			logger := log.StandardLogger()
			original := make(log.LevelHooks)
			for level, hooks := range logger.Hooks {
				original[level] = append([]log.Hook(nil), hooks...)
			}
			hook := logtest.NewGlobal()
			t.Cleanup(func() { logger.ReplaceHooks(original) })

			sg := protocols.NewServiceGroupWithStrategies(
				protocols.InitProtocolManager(func(tracer.Event) {}, tc.strategy),
				map[string]protocols.ServiceStrategy{tc.protocol: tc.strategy},
			)
			t.Cleanup(func() { _ = sg.StopAll(t.Context()) })

			cfg := parser.BeelzebubServiceConfiguration{Protocol: tc.protocol, Address: holder.Addr().String()}
			sg.Reload(nil, []parser.BeelzebubServiceConfiguration{cfg})
			for range 3 {
				sg.RetryPending()
			}

			errors := 0
			for _, entry := range hook.AllEntries() {
				if entry.Level == log.ErrorLevel {
					errors++
				}
			}
			assert.Equal(t, 1, errors, "only the reload's own error line is logged")
		})
	}
}
