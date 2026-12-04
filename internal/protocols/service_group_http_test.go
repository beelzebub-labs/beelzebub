package protocols_test

import (
	"io"
	"net"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/HTTP"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A real HTTP service whose port is taken at startup goes pending and starts
// on the first retry after the port is freed.
func TestServiceGroup_RetryPending_realPortFreed(t *testing.T) {
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := holder.Addr().String()

	logger := log.StandardLogger()
	original := make(log.LevelHooks)
	for level, hooks := range logger.Hooks {
		original[level] = append([]log.Hook(nil), hooks...)
	}
	hook := logtest.NewGlobal()
	t.Cleanup(func() { logger.ReplaceHooks(original) })

	strategy := &HTTP.HTTPStrategy{}
	sg := protocols.NewServiceGroupWithStrategies(
		protocols.InitProtocolManager(func(tracer.Event) {}, strategy),
		map[string]protocols.ServiceStrategy{"http": strategy},
	)
	t.Cleanup(func() { _ = strategy.StopAll(t.Context()) })

	cfg := parser.BeelzebubServiceConfiguration{
		Protocol: "http",
		Address:  addr,
		Commands: []parser.Command{{Regex: regexp.MustCompile("^/$"), StatusCode: http.StatusOK, Handler: "ok"}},
	}
	started, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{cfg})
	require.NoError(t, err)
	require.Zero(t, started)

	require.NoError(t, holder.Close())
	sg.RetryPending()

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + addr + "/")
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "ok", string(body))

	errors := 0
	for _, entry := range hook.AllEntries() {
		if entry.Level == log.ErrorLevel {
			errors++
		}
	}
	assert.Equal(t, 1, errors, "only the startup bind failure is logged as an error")
}
