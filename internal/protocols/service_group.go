package protocols

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	log "github.com/sirupsen/logrus"
)

type ServiceGroup struct {
	pm         *ProtocolManager
	strategies map[string]ServiceStrategy
	mu         sync.Mutex
	// The maps below are keyed by protocol:address and guarded by mu.
	// running holds the config each bound service runs with.
	running map[string]parser.BeelzebubServiceConfiguration
	// pending holds configs that failed to start and have nothing running.
	pending map[string]parser.BeelzebubServiceConfiguration
	// fallback holds configs that failed to start while the previous
	// config for the same key kept running.
	fallback map[string]parser.BeelzebubServiceConfiguration
}

func NewServiceGroup(tracerStrategy tracer.Strategy) *ServiceGroup {
	return NewServiceGroupFromRegistry(tracerStrategy)
}

func NewServiceGroupWithStrategies(pm *ProtocolManager, strategies map[string]ServiceStrategy) *ServiceGroup {
	return &ServiceGroup{
		pm:         pm,
		strategies: strategies,
		running:    make(map[string]parser.BeelzebubServiceConfiguration),
		pending:    make(map[string]parser.BeelzebubServiceConfiguration),
		fallback:   make(map[string]parser.BeelzebubServiceConfiguration),
	}
}

// SetTracer selects the capture boundary for services started from now on,
// including later reloads.
func (sg *ServiceGroup) SetTracer(capture tracer.Tracer) {
	sg.mu.Lock()
	defer sg.mu.Unlock()
	sg.pm.SetTracer(capture)
}

// InitServices starts configs and returns how many of them are now running.
// A TCP failure aborts with an error; any other failure is logged and the
// config goes pending. A duplicate of a key already started or pending is
// ignored, like Reload keeps only the first copy.
func (sg *ServiceGroup) InitServices(configs []parser.BeelzebubServiceConfiguration) (started int, err error) {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	for _, cfg := range configs {
		strategy := sg.strategyForProtocol(cfg.Protocol)
		if strategy == nil {
			log.Warnf("protocol %q not managed, skipping", cfg.Protocol)
			continue
		}
		key := serviceKey(cfg)
		if _, exists := sg.running[key]; exists {
			// A running config wins over a stale pending one.
			delete(sg.pending, key)
			log.Warnf("duplicate service %s in config, ignoring duplicate", key)
			continue
		}
		if _, exists := sg.pending[key]; exists {
			log.Warnf("duplicate service %s in config, ignoring duplicate", key)
			continue
		}
		if err := sg.pm.InitService(cfg, strategy); err != nil {
			if abortsStartup(cfg.Protocol) {
				return started, fmt.Errorf("error during init %s: %w", cfg.Protocol, err)
			}
			log.Errorf("error during init %s %s, continuing without it: %s", cfg.Protocol, cfg.Address, err.Error())
			sg.pending[key] = cfg
			continue
		}
		sg.running[key] = cfg
		started++
		log.Info(serviceReadyMessage(cfg))
	}
	return started, nil
}

// abortsStartup reports whether an init error for protocol stops startup.
// It mirrors the behaviour before hot reload: TCP bound synchronously and
// failed fast, while HTTP, SSH, TELNET and MCP bound in the background and
// only logged the error, leaving the other services running.
func abortsStartup(protocol string) bool {
	return strings.EqualFold(protocol, "tcp")
}

// Reload applies newConfigs one service at a time. oldConfigs decides what
// changed; running decides what to stop and what to fall back to. A failure
// only affects its own service: it falls back to the config that was running,
// or goes pending when nothing can run.
func (sg *ServiceGroup) Reload(oldConfigs, newConfigs []parser.BeelzebubServiceConfiguration) {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	log.Infof("Hot-reload: updating %d services", len(newConfigs))

	oldMap := buildConfigMap(oldConfigs)
	newMap := buildConfigMap(newConfigs)

	for key := range oldMap {
		if _, exists := newMap[key]; exists {
			continue
		}
		sg.stopRunning(key)
		delete(sg.pending, key)
		delete(sg.fallback, key)
	}

	seen := make(map[string]bool, len(newConfigs))
	for _, newCfg := range newConfigs {
		key := serviceKey(newCfg)
		if seen[key] {
			// Duplicate key: buildConfigMap kept the first one.
			continue
		}
		seen[key] = true
		if oldCfg, exists := oldMap[key]; exists && !configChanged(oldCfg, newCfg) {
			continue
		}
		if current, exists := sg.running[key]; exists && !configChanged(current, newCfg) {
			// Already running with this config (e.g. a revert to the
			// fallback): nothing to restart, only forget the failed one.
			delete(sg.fallback, key)
			delete(sg.pending, key)
			continue
		}
		strategy := sg.strategyForProtocol(newCfg.Protocol)
		if strategy == nil {
			log.Warnf("protocol %q not managed, skipping", newCfg.Protocol)
			continue
		}
		sg.replace(key, newCfg, strategy)
	}
}

// replace stops what runs under key, starts newCfg and, if that fails, falls
// back to the config that was running. Callers hold sg.mu.
func (sg *ServiceGroup) replace(key string, newCfg parser.BeelzebubServiceConfiguration, strategy ServiceStrategy) {
	previous, wasRunning := sg.stopRunning(key)

	err := sg.pm.InitService(newCfg, strategy)
	if err == nil {
		sg.running[key] = newCfg
		delete(sg.pending, key)
		delete(sg.fallback, key)
		log.Info(serviceReadyMessage(newCfg))
		return
	}
	log.Errorf("error starting %s: %v", key, err)

	if wasRunning {
		fallbackErr := sg.pm.InitService(previous, strategy)
		if fallbackErr == nil {
			sg.running[key] = previous
			sg.fallback[key] = newCfg
			delete(sg.pending, key)
			log.Warnf("running previous config for %s: %v", key, err)
			return
		}
		log.Errorf("previous config for %s also failed, service down: %v", key, fallbackErr)
	}
	sg.pending[key] = newCfg
	delete(sg.fallback, key)
}

// RetryPending starts every pending config again. A config that starts runs
// from now on; one that still fails stays pending and is only logged at debug
// level, since its first failure was already reported. Fallback configs are
// not retried: they wait for the next config change.
func (sg *ServiceGroup) RetryPending() {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	for key, cfg := range sg.pending {
		if _, exists := sg.running[key]; exists {
			// Already running: the pending config is stale.
			delete(sg.pending, key)
			continue
		}
		strategy := sg.strategyForProtocol(cfg.Protocol)
		if strategy == nil {
			continue
		}
		if err := sg.pm.InitService(cfg, strategy); err != nil {
			log.Debugf("retry %s still failing: %v", key, err)
			continue
		}
		sg.running[key] = cfg
		delete(sg.pending, key)
		log.Infof("%s %s recovered", strings.ToUpper(cfg.Protocol), cfg.Address)
	}
}

// stopRunning stops the service running under key, if any, and forgets it.
// It returns the config that was running. Callers hold sg.mu.
func (sg *ServiceGroup) stopRunning(key string) (parser.BeelzebubServiceConfiguration, bool) {
	cfg, ok := sg.running[key]
	if !ok {
		return cfg, false
	}
	delete(sg.running, key)
	strategy := sg.strategyForProtocol(cfg.Protocol)
	if strategy == nil {
		// The caller-owned strategy map no longer has it: nothing to call.
		return cfg, true
	}
	if err := sg.pm.StopService(cfg, strategy); err != nil {
		log.Errorf("error stopping %s: %s", key, err.Error())
	}
	return cfg, true
}

func (sg *ServiceGroup) StrategyForProtocol(protocol string) ServiceStrategy {
	sg.mu.Lock()
	defer sg.mu.Unlock()
	if sg.strategies == nil {
		return nil
	}
	return sg.strategies[strings.ToLower(protocol)]
}

// InitService starts one service and records it as running on success.
func (sg *ServiceGroup) InitService(cfg parser.BeelzebubServiceConfiguration, strategy ServiceStrategy) error {
	sg.mu.Lock()
	defer sg.mu.Unlock()
	if err := sg.pm.InitService(cfg, strategy); err != nil {
		return err
	}
	sg.running[serviceKey(cfg)] = cfg
	return nil
}

// StopAll stops every service and forgets all running, pending and fallback
// configs, so nothing is retried afterwards.
func (sg *ServiceGroup) StopAll(ctx context.Context) error {
	sg.mu.Lock()
	defer sg.mu.Unlock()
	clear(sg.running)
	clear(sg.pending)
	clear(sg.fallback)
	return sg.pm.StopAll(ctx)
}

func (sg *ServiceGroup) strategyForProtocol(protocol string) ServiceStrategy {
	if sg.strategies == nil {
		return nil
	}
	return sg.strategies[strings.ToLower(protocol)]
}

func serviceKey(cfg parser.BeelzebubServiceConfiguration) string {
	return cfg.Protocol + ":" + cfg.Address
}

func buildConfigMap(configs []parser.BeelzebubServiceConfiguration) map[string]parser.BeelzebubServiceConfiguration {
	m := make(map[string]parser.BeelzebubServiceConfiguration, len(configs))
	for _, cfg := range configs {
		key := serviceKey(cfg)
		if _, exists := m[key]; exists {
			log.Warnf("duplicate service %s in config, ignoring duplicate", key)
			continue
		}
		m[key] = cfg
	}
	return m
}

// hashConfig is a test seam for injecting HashCode failures.
var hashConfig = parser.BeelzebubServiceConfiguration.HashCode

func configChanged(oldCfg, newCfg parser.BeelzebubServiceConfiguration) bool {
	oldHash, err1 := hashConfig(oldCfg)
	newHash, err2 := hashConfig(newCfg)
	if err1 != nil || err2 != nil {
		return true
	}
	return oldHash != newHash
}

func serviceReadyMessage(cfg parser.BeelzebubServiceConfiguration) string {
	message := fmt.Sprintf("%s %s ready", strings.ToUpper(cfg.Protocol), cfg.Address)
	if cfg.Description != "" {
		message += fmt.Sprintf(" (%s, %d commands)", cfg.Description, len(cfg.Commands))
	} else {
		message += fmt.Sprintf(" (%d commands)", len(cfg.Commands))
	}
	return message
}
