package TELNET

import (
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
)

// logWaiter is a logrus hook that signals when an entry containing substr is
// logged, so tests can wait for log-only branches in background goroutines.
type logWaiter struct {
	substr string
	seen   chan struct{}
}

func (h *logWaiter) Levels() []log.Level { return log.AllLevels }

func (h *logWaiter) Fire(entry *log.Entry) error {
	if strings.Contains(entry.Message, h.substr) {
		select {
		case h.seen <- struct{}{}:
		default:
		}
	}
	return nil
}

// expectLog installs a hook for substr and returns a function that blocks until
// a matching entry is logged or fails the test after a timeout.
func expectLog(t *testing.T, substr string) func() {
	t.Helper()
	logger := log.StandardLogger()
	hook := &logWaiter{substr: substr, seen: make(chan struct{}, 1)}
	original := make(log.LevelHooks)
	for level, hooks := range logger.Hooks {
		original[level] = append([]log.Hook(nil), hooks...)
	}
	logger.AddHook(hook)
	t.Cleanup(func() { logger.ReplaceHooks(original) })
	return func() {
		t.Helper()
		select {
		case <-hook.seen:
		case <-time.After(5 * time.Second):
			t.Fatalf("log entry containing %q not seen", substr)
		}
	}
}
