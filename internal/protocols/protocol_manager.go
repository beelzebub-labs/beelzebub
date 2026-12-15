package protocols

import (
	"context"
	"errors"
	"sync"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
)

type ServiceStrategy interface {
	Init(beelzebubServiceConfiguration parser.BeelzebubServiceConfiguration, tracer tracer.Tracer) error
	// Stop closes the service's listener before returning and removes it
	// from the strategy's maps; open sessions keep running (draining).
	Stop(servConf parser.BeelzebubServiceConfiguration) error
	// StopAll closes every listener at once, lets live and draining
	// sessions end until ctx is done, then force-closes what is left.
	// A forced close at the deadline is not an error.
	StopAll(ctx context.Context) error
}

type ProtocolManager struct {
	strategies []ServiceStrategy
	tracer     tracer.Tracer
}

func InitProtocolManager(tracerStrategy tracer.Strategy, strategies ...ServiceStrategy) *ProtocolManager {
	return &ProtocolManager{
		tracer:     tracer.GetInstance(tracerStrategy),
		strategies: strategies,
	}
}

// Deprecated: InitProtocolManager now accepts all strategies at construction.
// SetProtocolStrategy is kept for test backward compatibility and has no
// effect on InitService (which takes the strategy as a parameter directly).
func (pm *ProtocolManager) SetProtocolStrategy(strategy ServiceStrategy) {
	pm.strategies = append(pm.strategies, strategy)
}

// SetTracer selects a capture boundary before any services are initialized.
func (pm *ProtocolManager) SetTracer(capture tracer.Tracer) {
	pm.tracer = capture
}

func (pm *ProtocolManager) InitService(beelzebubServiceConfiguration parser.BeelzebubServiceConfiguration, strategy ServiceStrategy) error {
	return strategy.Init(beelzebubServiceConfiguration, pm.tracer)
}

// StopAll stops every strategy concurrently under the same ctx, waits for all
// of them and returns their joined errors.
func (pm *ProtocolManager) StopAll(ctx context.Context) error {
	errs := make([]error, len(pm.strategies))
	var wg sync.WaitGroup
	for i, s := range pm.strategies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.StopAll(ctx)
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (pm *ProtocolManager) StopService(servConf parser.BeelzebubServiceConfiguration, strategy ServiceStrategy) error {
	return strategy.Stop(servConf)
}
