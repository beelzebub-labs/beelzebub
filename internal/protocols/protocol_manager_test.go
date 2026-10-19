package protocols

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockServiceStrategyValid struct {
}

type capturingService struct{ event tracer.Event }

func (s capturingService) Init(_ parser.BeelzebubServiceConfiguration, capture tracer.Tracer) error {
	capture.TraceEvent(s.event)
	return nil
}

func (capturingService) Stop(parser.BeelzebubServiceConfiguration) error { return nil }

func (capturingService) StopAll(context.Context) error { return nil }

func TestProtocolManagerUsesSelectedDurableCapture(t *testing.T) {
	want := tracer.Event{ID: "synthetic-session", Protocol: "HTTP"}
	var got tracer.Event
	service := capturingService{event: want}
	// The legacy strategy may become the process-wide tracer's strategy and
	// outlive this test, so it records instead of failing the test.
	var legacy atomic.Bool
	manager := InitProtocolManager(func(tracer.Event) { legacy.Store(true) }, service)
	manager.SetTracer(tracer.NewDurableTracer(func(ctx context.Context, event tracer.Event) error {
		require.NoError(t, ctx.Err())
		got = event
		return nil
	}))

	require.NoError(t, manager.InitService(parser.BeelzebubServiceConfiguration{}, service))
	require.False(t, legacy.Load(), "selected capture entered legacy strategy")
	require.Equal(t, want.ID, got.ID)
	require.Equal(t, want.Protocol, got.Protocol)
	require.NotEmpty(t, got.EventKey)
}

func (mockServiceStrategy mockServiceStrategyValid) Init(beelzebubServiceConfiguration parser.BeelzebubServiceConfiguration, tr tracer.Tracer) error {
	return nil
}

func (mockServiceStrategy mockServiceStrategyValid) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	return nil
}

func (mockServiceStrategy mockServiceStrategyValid) StopAll(context.Context) error {
	return nil
}

type mockServiceStrategyError struct {
}

func (mockServiceStrategy mockServiceStrategyError) Init(beelzebubServiceConfiguration parser.BeelzebubServiceConfiguration, tr tracer.Tracer) error {
	return errors.New("mockError")
}

func (mockServiceStrategy mockServiceStrategyError) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	return nil
}

func (mockServiceStrategy mockServiceStrategyError) StopAll(context.Context) error {
	return nil
}

func TestInitServiceManager(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}

	protocolManager := InitProtocolManager(mockTraceStrategy, mockServiceStrategyValid{})

	assert.NotNil(t, protocolManager.tracer)
	assert.Len(t, protocolManager.strategies, 1)
}

func TestInitServiceSuccess(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}

	protocolManager := InitProtocolManager(mockTraceStrategy, mockServiceStrategyValid{})

	protocolManager.SetProtocolStrategy(mockServiceStrategyValid{})

	assert.Nil(t, protocolManager.InitService(parser.BeelzebubServiceConfiguration{}, mockServiceStrategyValid{}))
}

func TestInitServiceError(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}

	protocolManager := InitProtocolManager(mockTraceStrategy, mockServiceStrategyError{})

	assert.NotNil(t, protocolManager.InitService(parser.BeelzebubServiceConfiguration{}, mockServiceStrategyError{}))
}

func TestSetProtocolStrategy_ChangesStrategy(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}

	protocolManager := InitProtocolManager(mockTraceStrategy, mockServiceStrategyError{})

	// Error strategy initially returns an error.
	assert.Error(t, protocolManager.InitService(parser.BeelzebubServiceConfiguration{}, mockServiceStrategyError{}))

	// After switching to the valid strategy, InitService should succeed.
	protocolManager.SetProtocolStrategy(mockServiceStrategyValid{})
	assert.NoError(t, protocolManager.InitService(parser.BeelzebubServiceConfiguration{}, mockServiceStrategyValid{}))
}

func TestInitProtocolManager_TracerNonNil(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}

	protocolManager := InitProtocolManager(mockTraceStrategy, mockServiceStrategyValid{})

	assert.NotNil(t, protocolManager.tracer)
	assert.Len(t, protocolManager.strategies, 1)
}

func TestInitService_PassesConfigToStrategy(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}

	var captured parser.BeelzebubServiceConfiguration
	wantConf := parser.BeelzebubServiceConfiguration{Address: "0.0.0.0:8080", Protocol: "ssh"}

	rec := &recorderStrategy{captured: &captured}
	protocolManager := InitProtocolManager(mockTraceStrategy, rec)

	assert.NoError(t, protocolManager.InitService(wantConf, rec))
	assert.Equal(t, wantConf, captured)
}

type recorderStrategy struct {
	captured *parser.BeelzebubServiceConfiguration
}

func (r *recorderStrategy) Init(conf parser.BeelzebubServiceConfiguration, _ tracer.Tracer) error {
	*r.captured = conf
	return nil
}

func (r *recorderStrategy) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	return nil
}

func (r *recorderStrategy) StopAll(context.Context) error {
	return nil
}

type mockServiceStrategyStopAllError struct {
}

func (mockServiceStrategy mockServiceStrategyStopAllError) Init(beelzebubServiceConfiguration parser.BeelzebubServiceConfiguration, tr tracer.Tracer) error {
	return nil
}

func (s mockServiceStrategyStopAllError) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	return nil
}

func (s mockServiceStrategyStopAllError) StopAll(context.Context) error {
	return errors.New("stopAllError")
}

type mockServiceStrategyCallCounter struct {
	stopAllCalled int
}

func (m *mockServiceStrategyCallCounter) Init(beelzebubServiceConfiguration parser.BeelzebubServiceConfiguration, tr tracer.Tracer) error {
	return nil
}

func (m *mockServiceStrategyCallCounter) Stop(servConf parser.BeelzebubServiceConfiguration) error {
	return nil
}

func (m *mockServiceStrategyCallCounter) StopAll(context.Context) error {
	m.stopAllCalled++
	return nil
}

func TestStopAll_CallsAllStrategies(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}
	counter1 := &mockServiceStrategyCallCounter{}
	counter2 := &mockServiceStrategyCallCounter{}

	pm := InitProtocolManager(mockTraceStrategy, counter1, counter2)
	err := pm.StopAll(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 1, counter1.stopAllCalled)
	assert.Equal(t, 1, counter2.stopAllCalled)
}

func TestStopAll_EmptyStrategies(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}
	pm := InitProtocolManager(mockTraceStrategy)

	err := pm.StopAll(context.Background())
	assert.NoError(t, err)
}

func TestStopAll_ReturnsJoinedErrors(t *testing.T) {
	mockTraceStrategy := func(event tracer.Event) {}
	pm := InitProtocolManager(mockTraceStrategy, mockServiceStrategyStopAllError{}, mockServiceStrategyValid{})

	err := pm.StopAll(context.Background())
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "stopAllError")
}

type ctxBlockingStrategy struct {
	deadline chan time.Time
	err      error
}

func (s *ctxBlockingStrategy) Init(parser.BeelzebubServiceConfiguration, tracer.Tracer) error {
	return nil
}
func (s *ctxBlockingStrategy) Stop(parser.BeelzebubServiceConfiguration) error { return nil }
func (s *ctxBlockingStrategy) StopAll(ctx context.Context) error {
	d, _ := ctx.Deadline()
	s.deadline <- d
	<-ctx.Done()
	return s.err
}

func TestProtocolManager_StopAll_parallel(t *testing.T) {
	a := &ctxBlockingStrategy{deadline: make(chan time.Time, 1)}
	b := &ctxBlockingStrategy{deadline: make(chan time.Time, 1)}
	pm := InitProtocolManager(func(tracer.Event) {}, a, b)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	assert.NoError(t, pm.StopAll(ctx))
	assert.Less(t, time.Since(start), 180*time.Millisecond)

	want, _ := ctx.Deadline()
	assert.Equal(t, want, <-a.deadline)
	assert.Equal(t, want, <-b.deadline)
}

func TestProtocolManager_StopAll_joinsErrors(t *testing.T) {
	a := &ctxBlockingStrategy{deadline: make(chan time.Time, 1), err: errors.New("err-a")}
	b := &ctxBlockingStrategy{deadline: make(chan time.Time, 1), err: errors.New("err-b")}
	pm := InitProtocolManager(func(tracer.Event) {}, a, b)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := pm.StopAll(ctx)
	assert.ErrorContains(t, err, "err-a")
	assert.ErrorContains(t, err, "err-b")
}
