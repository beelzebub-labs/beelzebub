package protocols

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockStrategy struct {
	initErr error
	stopErr error
	initCfg parser.BeelzebubServiceConfiguration
	// initErrs fails Init for configs whose Description is a key.
	initErrs map[string]error
	inits    []parser.BeelzebubServiceConfiguration
	stops    []parser.BeelzebubServiceConfiguration
	// failTimes fails the next failTimes Init calls with errFailTimes.
	failTimes int
}

var errFailTimes = errors.New("address already in use")

func (m *mockStrategy) Init(cfg parser.BeelzebubServiceConfiguration, _ tracer.Tracer) error {
	m.initCfg = cfg
	m.inits = append(m.inits, cfg)
	if m.failTimes > 0 {
		m.failTimes--
		return errFailTimes
	}
	if err, ok := m.initErrs[cfg.Description]; ok {
		return err
	}
	return m.initErr
}

func (m *mockStrategy) Stop(cfg parser.BeelzebubServiceConfiguration) error {
	m.stops = append(m.stops, cfg)
	return m.stopErr
}

func (m *mockStrategy) StopAll(context.Context) error {
	return m.stopErr
}

func TestServiceGroup_InitServices_success(t *testing.T) {
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, &mockStrategy{}),
		map[string]ServiceStrategy{"ssh": &mockStrategy{}},
	)

	started, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
	})
	assert.NoError(t, err)
	assert.Equal(t, 1, started)
}

func TestServiceReadyMessage(t *testing.T) {
	assert.Equal(t,
		"HTTP :80 ready (Wordpress 6.0, 2 commands)",
		serviceReadyMessage(parser.BeelzebubServiceConfiguration{
			Protocol:    "http",
			Address:     ":80",
			Description: "Wordpress 6.0",
			Commands:    []parser.Command{{}, {}},
		}),
	)
	assert.Equal(t,
		"SSH :2222 ready (0 commands)",
		serviceReadyMessage(parser.BeelzebubServiceConfiguration{
			Protocol: "ssh",
			Address:  ":2222",
		}),
	)
}

func TestServiceGroup_InitServices_unknownProtocol(t *testing.T) {
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}),
		map[string]ServiceStrategy{},
	)

	started, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{
		{Protocol: "unknown", Address: ":9999"},
	})
	assert.NoError(t, err)
	assert.Zero(t, started)
}

func TestServiceGroup_InitServices_strategyError(t *testing.T) {
	strategy := &mockStrategy{initErr: errors.New("init failure")}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, strategy),
		map[string]ServiceStrategy{"tcp": strategy},
	)

	_, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{{Protocol: "tcp", Address: ":22"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "error during init tcp")
}

// Before hot reload, HTTP, SSH, TELNET and MCP bound in the background, so a
// port clash only logged an error. Startup must keep the other services.
func TestServiceGroup_InitServices_nonTCPErrorDoesNotAbort(t *testing.T) {
	for _, protocol := range []string{"http", "ssh", "telnet", "mcp", "SSH"} {
		t.Run(protocol, func(t *testing.T) {
			failing := &mockStrategy{initErr: errors.New("address already in use")}
			ok := &mockStrategy{}
			sg := NewServiceGroupWithStrategies(
				InitProtocolManager(func(tracer.Event) {}, failing, ok),
				map[string]ServiceStrategy{strings.ToLower(protocol): failing, "other": ok},
			)

			_, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{
				{Protocol: protocol, Address: ":22"},
				{Protocol: "other", Address: ":23"},
			})
			require.NoError(t, err)
			assert.Equal(t, ":23", ok.initCfg.Address, "later services still start")
		})
	}
}

// A config whose protocol has no strategy is kept in the stored list; removing
// or changing it on reload must not call Stop on a nil strategy.
func TestServiceGroup_Reload_unmanagedProtocolRemovedOrChanged(t *testing.T) {
	ssh := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ssh),
		map[string]ServiceStrategy{"ssh": ssh},
	)
	old := []parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
		{Protocol: "ftp", Address: ":21"},
	}
	_, err := sg.InitServices(old)
	require.NoError(t, err)

	changed := []parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
		{Protocol: "ftp", Address: ":21", Description: "changed"},
	}
	require.NotPanics(t, func() { sg.Reload(old, changed) })

	removed := []parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222"}}
	require.NotPanics(t, func() { sg.Reload(changed, removed) })
}

func TestServiceGroup_Reload_noChanges(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"ssh": m},
	)

	configs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
	}
	_, err := sg.InitServices(configs)
	require.NoError(t, err)

	sg.Reload(configs, configs)
	assert.Len(t, m.inits, 1, "an unchanged service is not restarted")
	assert.Empty(t, m.stops)
}

func TestServiceGroup_Reload_newService(t *testing.T) {
	ssh := &mockStrategy{}
	http := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ssh, http),
		map[string]ServiceStrategy{"ssh": ssh, "http": http},
	)

	old := []parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
	}
	_, err := sg.InitServices(old)
	require.NoError(t, err)

	new := []parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
		{Protocol: "http", Address: ":8080"},
	}
	sg.Reload(old, new)
	assert.Contains(t, sg.running, "http::8080")
	assert.Contains(t, sg.running, "ssh::2222")
}

func TestServiceGroup_Reload_removedService(t *testing.T) {
	ssh := &mockStrategy{}
	http := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ssh, http),
		map[string]ServiceStrategy{"ssh": ssh, "http": http},
	)

	_, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
		{Protocol: "http", Address: ":8080"},
	})
	require.NoError(t, err)

	sg.Reload(
		[]parser.BeelzebubServiceConfiguration{
			{Protocol: "ssh", Address: ":2222"},
			{Protocol: "http", Address: ":8080"},
		},
		[]parser.BeelzebubServiceConfiguration{
			{Protocol: "ssh", Address: ":2222"},
		},
	)
	assert.Len(t, http.stops, 1)
	assert.NotContains(t, sg.running, "http::8080")
}

// A new service that fails to start goes pending; the removed one is still
// stopped and nothing is rolled back.
func TestServiceGroup_Reload_newServiceFails_goesPending(t *testing.T) {
	ssh := &mockStrategy{}
	bad := &mockStrategy{initErr: errors.New("start failure")}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ssh, bad),
		map[string]ServiceStrategy{"ssh": ssh, "bad": bad},
	)

	_, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
	})
	require.NoError(t, err)
	hook := captureLogs(t)

	sg.Reload(
		[]parser.BeelzebubServiceConfiguration{
			{Protocol: "ssh", Address: ":2222"},
		},
		[]parser.BeelzebubServiceConfiguration{
			{Protocol: "bad", Address: ":9999"},
		},
	)
	assert.Len(t, ssh.stops, 1)
	assert.Len(t, ssh.inits, 1, "the removed service is not restarted")
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{
		"bad::9999": {Protocol: "bad", Address: ":9999"},
	}, sg.pending)
	assert.Empty(t, sg.running)
	assert.Empty(t, sg.fallback)
	assert.Equal(t, 1, countLevel(hook, log.ErrorLevel))
	assert.Zero(t, countLevel(hook, log.WarnLevel))
}

func TestServiceGroup_Reload_duplicateKey(t *testing.T) {
	configs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
		{Protocol: "ssh", Address: ":2222"},
	}
	mapped := buildConfigMap(configs)
	assert.Len(t, mapped, 1)
}

func TestServiceGroup_StopAll(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"ssh": m},
	)

	err := sg.StopAll(context.Background())
	assert.NoError(t, err)
}

func TestServiceGroup_StopAll_clearsState(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"ssh": m},
	)
	sg.running["ssh::1"] = parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":1"}
	sg.pending["ssh::2"] = parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":2"}
	sg.fallback["ssh::3"] = parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":3"}

	require.NoError(t, sg.StopAll(context.Background()))

	assert.Empty(t, sg.running)
	assert.Empty(t, sg.pending)
	assert.Empty(t, sg.fallback)
	sg.RetryPending()
	assert.Empty(t, m.inits, "nothing is retried after StopAll")
}

func TestServiceGroup_configChanged_differentHash(t *testing.T) {
	a := parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":2222", Description: "old"}
	b := parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":2222", Description: "new"}
	assert.True(t, configChanged(a, b))
}

func TestServiceGroup_configChanged_sameHash(t *testing.T) {
	a := parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":2222"}
	b := parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":2222"}
	assert.False(t, configChanged(a, b))
}

// A Stop error on a removed service is logged; the new services still start.
func TestServiceGroup_Reload_StopErrorOnRemovedService(t *testing.T) {
	ssh := &mockStrategy{stopErr: errors.New("stop failure")}
	good := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ssh, good),
		map[string]ServiceStrategy{"ssh": ssh, "good": good},
	)

	_, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{
		{Protocol: "ssh", Address: ":2222"},
	})
	require.NoError(t, err)
	hook := captureLogs(t)

	sg.Reload(
		[]parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222"}},
		[]parser.BeelzebubServiceConfiguration{{Protocol: "good", Address: ":8080"}},
	)
	assert.Equal(t, 1, countLevel(hook, log.ErrorLevel))
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{
		"good::8080": {Protocol: "good", Address: ":8080"},
	}, sg.running)
}

func TestStrategyForProtocol_CaseInsensitive(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"ssh": m},
	)

	strategy := sg.strategyForProtocol("SSH")
	assert.NotNil(t, strategy)

	strategy = sg.strategyForProtocol("Ssh")
	assert.NotNil(t, strategy)

	strategy = sg.strategyForProtocol("ssh")
	assert.NotNil(t, strategy)
}

func TestStrategyForProtocol_ReturnsNilForUnknown(t *testing.T) {
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}),
		map[string]ServiceStrategy{"ssh": &mockStrategy{}},
	)

	strategy := sg.strategyForProtocol("nonexistent")
	assert.Nil(t, strategy)
}

func TestServiceGroup_StrategyForProtocol_Locks(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"ssh": m},
	)

	strategy := sg.StrategyForProtocol("ssh")
	assert.NotNil(t, strategy)
	// Thread-safe public accessor should also handle nil map
	sg2 := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}),
		nil,
	)
	assert.Nil(t, sg2.StrategyForProtocol("ssh"))
}

func TestServiceGroup_InitService(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"ssh": m},
	)

	err := sg.InitService(
		parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":2222"},
		m,
	)
	assert.NoError(t, err)
	assert.Contains(t, sg.running, "ssh::2222")
}

func TestServiceGroup_InitService_Error(t *testing.T) {
	m := &mockStrategy{initErr: errors.New("init failure")}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"ssh": m},
	)

	err := sg.InitService(
		parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":2222"},
		m,
	)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "init failure")
	assert.Empty(t, sg.running)
}

func TestStrategyForProtocol_NilMap(t *testing.T) {
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}),
		nil,
	)

	strategy := sg.strategyForProtocol("ssh")
	assert.Nil(t, strategy)
}

// captureLogs records every entry logged through the global logger for the
// rest of the test and restores the logger's hooks afterwards.
func captureLogs(t *testing.T) *logtest.Hook {
	t.Helper()
	logger := log.StandardLogger()
	original := make(log.LevelHooks)
	for level, hooks := range logger.Hooks {
		original[level] = append([]log.Hook(nil), hooks...)
	}
	hook := logtest.NewGlobal()
	t.Cleanup(func() { logger.ReplaceHooks(original) })
	return hook
}

func countLevel(hook *logtest.Hook, level log.Level) int {
	n := 0
	for _, entry := range hook.AllEntries() {
		if entry.Level == level {
			n++
		}
	}
	return n
}

func TestServiceGroup_Reload_failureDoesNotRollBackOthers(t *testing.T) {
	a := &mockStrategy{}
	b := &mockStrategy{initErrs: map[string]error{"b-new": errors.New("bind failure")}}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, a, b),
		map[string]ServiceStrategy{"a": a, "b": b},
	)
	old := []parser.BeelzebubServiceConfiguration{
		{Protocol: "a", Address: ":1", Description: "a-old"},
		{Protocol: "b", Address: ":2", Description: "b-old"},
	}
	_, err := sg.InitServices(old)
	require.NoError(t, err)
	hook := captureLogs(t)

	newCfgs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "a", Address: ":1", Description: "a-new"},
		{Protocol: "b", Address: ":2", Description: "b-new"},
	}
	sg.Reload(old, newCfgs)

	assert.Equal(t, newCfgs[0], sg.running["a::1"])
	assert.Equal(t, old[1], sg.running["b::2"])
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"b::2": newCfgs[1]}, sg.fallback)
	assert.Empty(t, sg.pending)
	assert.Equal(t, []parser.BeelzebubServiceConfiguration{old[0]}, a.stops, "a is stopped once, not rolled back")
	assert.Equal(t, []parser.BeelzebubServiceConfiguration{old[1]}, b.stops)
	assert.Equal(t, []parser.BeelzebubServiceConfiguration{old[1], newCfgs[1], old[1]}, b.inits)

	require.Equal(t, 1, countLevel(hook, log.ErrorLevel))
	require.Equal(t, 1, countLevel(hook, log.WarnLevel))
	for _, entry := range hook.AllEntries() {
		switch entry.Level {
		case log.ErrorLevel:
			assert.Equal(t, "error starting b::2: bind failure", entry.Message)
		case log.WarnLevel:
			assert.Equal(t, "running previous config for b::2: bind failure", entry.Message)
		}
	}
}

func TestServiceGroup_Reload_failureWithoutFallback_goesPending(t *testing.T) {
	b := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	old := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-old"}}
	_, err := sg.InitServices(old)
	require.NoError(t, err)

	b.initErrs = map[string]error{
		"b-new": errors.New("new bind failure"),
		"b-old": errors.New("old bind failure"),
	}
	hook := captureLogs(t)
	newCfgs := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-new"}}
	sg.Reload(old, newCfgs)

	require.Equal(t, 2, countLevel(hook, log.ErrorLevel))
	assert.Zero(t, countLevel(hook, log.WarnLevel))
	var errs []string
	for _, entry := range hook.AllEntries() {
		if entry.Level == log.ErrorLevel {
			errs = append(errs, entry.Message)
		}
	}
	assert.Equal(t, []string{
		"error starting b::2: new bind failure",
		"previous config for b::2 also failed, service down: old bind failure",
	}, errs)

	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"b::2": newCfgs[0]}, sg.pending)
	assert.NotContains(t, sg.running, "b::2")
	assert.Empty(t, sg.fallback)
	assert.Equal(t, []parser.BeelzebubServiceConfiguration{old[0], newCfgs[0], old[0]}, b.inits)
}

func TestServiceGroup_Reload_removedPendingService_dropped(t *testing.T) {
	b := &mockStrategy{initErr: errors.New("bind failure")}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	cfgs := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2"}}
	started, err := sg.InitServices(cfgs)
	require.NoError(t, err)
	require.Zero(t, started)
	require.Contains(t, sg.pending, "b::2")

	sg.Reload(cfgs, nil)

	assert.Empty(t, b.stops, "a pending service is not bound, so it is not stopped")
	assert.Empty(t, sg.pending)
	assert.Empty(t, sg.running)
}

func TestServiceGroup_Reload_fallbackReplacedOnNextChange(t *testing.T) {
	b := &mockStrategy{initErrs: map[string]error{"b-new": errors.New("bind failure")}}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	old := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-old"}}
	_, err := sg.InitServices(old)
	require.NoError(t, err)
	mid := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-new"}}
	sg.Reload(old, mid)
	require.Contains(t, sg.fallback, "b::2")

	newer := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-newer"}}
	sg.Reload(mid, newer)

	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"b::2": newer[0]}, sg.running)
	assert.Empty(t, sg.fallback)
	assert.Empty(t, sg.pending)
	assert.Equal(t, []parser.BeelzebubServiceConfiguration{old[0], old[0]}, b.stops, "the running old config is stopped, not the failed one")
}

func TestServiceGroup_Reload_pendingStartsOnNextChange(t *testing.T) {
	b := &mockStrategy{initErrs: map[string]error{"b-new": errors.New("bind failure")}}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	mid := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-new"}}
	_, err := sg.InitServices(mid)
	require.NoError(t, err)
	require.Contains(t, sg.pending, "b::2")

	newer := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-newer"}}
	sg.Reload(mid, newer)

	assert.Empty(t, b.stops, "nothing was running, so nothing is stopped")
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"b::2": newer[0]}, sg.running)
	assert.Empty(t, sg.pending)
}

func TestServiceGroup_Reload_removedFallbackService_stopsRunningOld(t *testing.T) {
	b := &mockStrategy{initErrs: map[string]error{"b-new": errors.New("bind failure")}}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	old := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-old"}}
	_, err := sg.InitServices(old)
	require.NoError(t, err)
	mid := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-new"}}
	sg.Reload(old, mid)
	require.Contains(t, sg.fallback, "b::2")

	sg.Reload(mid, nil)

	assert.Equal(t, []parser.BeelzebubServiceConfiguration{old[0], old[0]}, b.stops)
	assert.Empty(t, sg.running)
	assert.Empty(t, sg.fallback)
}

func TestServiceGroup_Reload_duplicateNewKeyStartsOnce(t *testing.T) {
	b := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	sg.Reload(nil, []parser.BeelzebubServiceConfiguration{
		{Protocol: "b", Address: ":2", Description: "first"},
		{Protocol: "b", Address: ":2", Description: "second"},
	})
	require.Len(t, b.inits, 1)
	assert.Equal(t, "first", sg.running["b::2"].Description)
}

func TestServiceGroup_InitServices_nonTCPFailurePending(t *testing.T) {
	ok := &mockStrategy{}
	bad := &mockStrategy{initErr: errors.New("address already in use")}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ok, bad),
		map[string]ServiceStrategy{"ssh": ok, "http": bad},
	)
	hook := captureLogs(t)

	started, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: ":80"},
		{Protocol: "ssh", Address: ":22"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, started)
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{
		"http::80": {Protocol: "http", Address: ":80"},
	}, sg.pending)
	assert.Contains(t, sg.running, "ssh::22")
	assert.Equal(t, 1, countLevel(hook, log.ErrorLevel))
}

// A duplicate config at startup is ignored: the key that runs never goes
// pending because its twin cannot bind.
func TestServiceGroup_InitServices_duplicateKeyNotPending(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"http": m},
	)
	first := parser.BeelzebubServiceConfiguration{Protocol: "http", Address: ":80", Description: "first"}
	second := parser.BeelzebubServiceConfiguration{Protocol: "http", Address: ":80", Description: "second"}
	m.initErrs = map[string]error{"second": errors.New("address already in use")}

	started, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{first, second})
	require.NoError(t, err)
	assert.Equal(t, 1, started)
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"http::80": first}, sg.running)
	assert.Empty(t, sg.pending)
}

// Cloud reverting to the config that already runs as fallback restarts
// nothing and just forgets the failed config.
func TestServiceGroup_Reload_revertToRunningFallback_noRestart(t *testing.T) {
	b := &mockStrategy{initErrs: map[string]error{"b-new": errors.New("bind failure")}}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	old := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-old"}}
	_, err := sg.InitServices(old)
	require.NoError(t, err)
	mid := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-new"}}
	sg.Reload(old, mid)
	require.Contains(t, sg.fallback, "b::2")
	inits, stops := len(b.inits), len(b.stops)

	sg.Reload(mid, old)

	assert.Len(t, b.inits, inits, "no Init")
	assert.Len(t, b.stops, stops, "no Stop")
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"b::2": old[0]}, sg.running)
	assert.Empty(t, sg.fallback)
	assert.Empty(t, sg.pending)
}

func TestServiceGroup_RetryPending_recoversOnceAndLogsInfo(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"http": m},
	)
	cfg := parser.BeelzebubServiceConfiguration{Protocol: "http", Address: ":80"}
	m.failTimes = 1
	started, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{cfg})
	require.NoError(t, err)
	require.Zero(t, started)
	require.Contains(t, sg.pending, "http::80")

	hook := captureLogs(t)
	m.failTimes = 2
	sg.RetryPending()
	sg.RetryPending()
	sg.RetryPending()

	assert.Zero(t, countLevel(hook, log.ErrorLevel))
	var recovered []string
	for _, entry := range hook.AllEntries() {
		if entry.Level == log.InfoLevel && strings.Contains(entry.Message, "recovered") {
			recovered = append(recovered, entry.Message)
		}
	}
	assert.Equal(t, []string{"HTTP :80 recovered"}, recovered)
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"http::80": cfg}, sg.running)
	assert.Empty(t, sg.pending)
	assert.Empty(t, sg.fallback)
	assert.Len(t, m.inits, 4, "1 startup + 2 failed retries + 1 successful retry")
}

func TestServiceGroup_RetryPending_skipsFallback(t *testing.T) {
	b := &mockStrategy{initErrs: map[string]error{"b-new": errors.New("bind failure")}}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	old := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-old"}}
	_, err := sg.InitServices(old)
	require.NoError(t, err)
	mid := []parser.BeelzebubServiceConfiguration{{Protocol: "b", Address: ":2", Description: "b-new"}}
	sg.Reload(old, mid)
	require.Contains(t, sg.fallback, "b::2")
	inits := len(b.inits)

	sg.RetryPending()

	assert.Len(t, b.inits, inits, "a fallback key is not retried")
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"b::2": mid[0]}, sg.fallback)
	assert.Equal(t, old[0], sg.running["b::2"])
}

func TestServiceGroup_RetryPending_skipsRunningKey(t *testing.T) {
	m := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, m),
		map[string]ServiceStrategy{"http": m},
	)
	cfg := parser.BeelzebubServiceConfiguration{Protocol: "http", Address: ":80"}
	sg.running["http::80"] = cfg
	sg.pending["http::80"] = cfg

	sg.RetryPending()

	assert.Empty(t, m.inits)
}

// The strategy map belongs to the caller; a pending config whose strategy was
// dropped from it stays pending instead of calling Init on nil.
func TestServiceGroup_RetryPending_strategyGone(t *testing.T) {
	sg := NewServiceGroupWithStrategies(InitProtocolManager(func(tracer.Event) {}), map[string]ServiceStrategy{})
	cfg := parser.BeelzebubServiceConfiguration{Protocol: "http", Address: ":80"}
	sg.pending["http::80"] = cfg

	require.NotPanics(t, sg.RetryPending)

	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"http::80": cfg}, sg.pending)
}

// A duplicate of a key whose first copy went pending is ignored, like Reload
// keeps the first copy, instead of overwriting the pending config.
func TestServiceGroup_InitServices_duplicateOfPendingIgnored(t *testing.T) {
	b := &mockStrategy{initErrs: map[string]error{"first": errors.New("bind failure")}}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	cfgs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "b", Address: ":2", Description: "first"},
		{Protocol: "b", Address: ":2", Description: "second"},
	}
	hook := captureLogs(t)
	started, err := sg.InitServices(cfgs)
	require.NoError(t, err)
	assert.Zero(t, started)
	assert.Equal(t, map[string]parser.BeelzebubServiceConfiguration{"b::2": cfgs[0]}, sg.pending)
	assert.Empty(t, sg.running)
	assert.Equal(t, []parser.BeelzebubServiceConfiguration{cfgs[0]}, b.inits, "the duplicate is not started")
	assert.Equal(t, 1, countLevel(hook, log.WarnLevel))
}

func TestServiceGroup_InitServices_runningKeyDropsStalePending(t *testing.T) {
	b := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	cfg := parser.BeelzebubServiceConfiguration{Protocol: "b", Address: ":2"}
	sg.running["b::2"] = cfg
	sg.pending["b::2"] = cfg

	started, err := sg.InitServices([]parser.BeelzebubServiceConfiguration{cfg})
	require.NoError(t, err)
	assert.Zero(t, started)
	assert.Empty(t, sg.pending)
	assert.Equal(t, cfg, sg.running["b::2"])
	assert.Empty(t, b.inits)
}

func TestServiceGroup_RetryPending_runningKeyDropsStalePending(t *testing.T) {
	b := &mockStrategy{}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, b),
		map[string]ServiceStrategy{"b": b},
	)
	cfg := parser.BeelzebubServiceConfiguration{Protocol: "b", Address: ":2"}
	sg.running["b::2"] = cfg
	sg.pending["b::2"] = cfg

	sg.RetryPending()
	assert.Empty(t, sg.pending)
	assert.Equal(t, cfg, sg.running["b::2"])
	assert.Empty(t, b.inits)
}
