package builder

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type deadlineStrategy struct {
	deadline chan time.Time
	entered  chan struct{}
	release  chan struct{}
	block    bool
}

func (s *deadlineStrategy) Init(parser.BeelzebubServiceConfiguration, tracer.Tracer) error {
	return nil
}
func (s *deadlineStrategy) Stop(parser.BeelzebubServiceConfiguration) error { return nil }
func (s *deadlineStrategy) StopAll(ctx context.Context) error {
	d, _ := ctx.Deadline()
	s.deadline <- d
	close(s.entered)
	if s.block {
		<-s.release
		<-ctx.Done()
	}
	return nil
}

func newDeadlineBuilder(block bool) (*Builder, *deadlineStrategy) {
	s := &deadlineStrategy{deadline: make(chan time.Time, 1), entered: make(chan struct{}), release: make(chan struct{}), block: block}
	pm := protocols.InitProtocolManager(func(tracer.Event) {}, s)
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.serviceGroup = protocols.NewServiceGroupWithStrategies(pm, map[string]protocols.ServiceStrategy{"http": s})
	return b, s
}

func TestBuilder_Close_usesShutdownDeadline(t *testing.T) {
	b, s := newDeadlineBuilder(false)

	before := time.Now()
	require.NoError(t, b.Close())

	d := <-s.deadline
	assert.WithinDuration(t, before.Add(5*time.Second), d, 100*time.Millisecond)
}

func TestBuilder_Close_inFlightDeployDoesNotHang(t *testing.T) {
	old := shutdownDeadline
	shutdownDeadline = 200 * time.Millisecond
	t.Cleanup(func() { shutdownDeadline = old })

	b, s := newDeadlineBuilder(true)

	closed := make(chan error, 1)
	start := time.Now()
	go func() { closed <- b.Close() }()
	<-s.entered // Close holds reloadMu and is inside StopAll

	deployed := make(chan error, 1)
	deployStarted := make(chan struct{})
	go func() {
		close(deployStarted)
		deployed <- b.DeployService(parser.BeelzebubServiceConfiguration{Protocol: "http", Address: "127.0.0.1:0"})
	}()

	// StopAll stays inside until release, so Close keeps holding reloadMu.
	// After a short settle the deploy, which only blocks on reloadMu, must
	// still be waiting for it.
	<-deployStarted
	time.Sleep(50 * time.Millisecond)
	select {
	case err := <-deployed:
		t.Fatalf("DeployService returned while Close held reloadMu: %v", err)
	default:
	}
	close(s.release)

	select {
	case err := <-closed:
		assert.NoError(t, err)
		assert.Less(t, time.Since(start), 600*time.Millisecond)
	case <-time.After(2 * time.Second):
		t.Fatal("Close hung")
	}
	select {
	case err := <-deployed:
		assert.ErrorContains(t, err, "builder is closing")
	case <-time.After(2 * time.Second):
		t.Fatal("DeployService hung")
	}
}

// Close must not wait for an in-flight /metrics request: as on main, the
// Prometheus server is closed, not gracefully shut down.
func TestBuilder_Close_hungMetricsRequestDoesNotBlock(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(entered)
		<-release
	})}
	go srv.Serve(l)

	go func() {
		resp, err := http.Get("http://" + l.Addr().String() + "/metrics")
		if err == nil {
			resp.Body.Close()
		}
	}()
	<-entered

	b := NewBuilder()
	b.prometheusServer = srv
	closed := make(chan error, 1)
	start := time.Now()
	go func() { closed <- b.Close() }()
	select {
	case err := <-closed:
		require.NoError(t, err)
		assert.Less(t, time.Since(start), 500*time.Millisecond)
	case <-time.After(time.Second):
		t.Fatal("Close waited for the in-flight metrics request")
	}
	assert.Nil(t, b.prometheusServer)
}
