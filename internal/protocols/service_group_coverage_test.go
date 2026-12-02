package protocols

import (
	"errors"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mapMutatingStrategy removes a protocol from the group's strategy map when it
// is stopped, as a caller that owns the map passed to
// NewServiceGroupWithStrategies may do.
type mapMutatingStrategy struct {
	mockStrategy
	strategies map[string]ServiceStrategy
	remove     string
}

func (m *mapMutatingStrategy) Stop(cfg parser.BeelzebubServiceConfiguration) error {
	delete(m.strategies, m.remove)
	return m.mockStrategy.Stop(cfg)
}

func TestServiceGroup_Reload_StopErrorIsLoggedAndReloadContinues(t *testing.T) {
	ssh := &mockStrategy{stopErr: errors.New("stop failure")}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ssh),
		map[string]ServiceStrategy{"ssh": ssh},
	)

	err := sg.Reload(
		[]parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222", Description: "old"}},
		[]parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222", Description: "new"}},
	)
	require.NoError(t, err)
	assert.Equal(t, "new", ssh.initCfg.Description)
}

func TestServiceGroup_Reload_RollbackRestartFailure(t *testing.T) {
	ssh := &mockStrategy{initErr: errors.New("restart failure")}
	bad := &mockStrategy{initErr: errors.New("start failure")}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ssh, bad),
		map[string]ServiceStrategy{"ssh": ssh, "bad": bad},
	)

	err := sg.Reload(
		[]parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222"}},
		[]parser.BeelzebubServiceConfiguration{{Protocol: "bad", Address: ":9999"}},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reload failed, rolled back")
	assert.Equal(t, ":2222", ssh.initCfg.Address, "rollback must try to restart the stopped service")
}

func TestServiceGroup_Reload_RollbackSkipsStrategyRemovedFromMap(t *testing.T) {
	strategies := map[string]ServiceStrategy{}
	ssh := &mapMutatingStrategy{strategies: strategies, remove: "ssh"}
	bad := &mockStrategy{initErr: errors.New("start failure")}
	strategies["ssh"] = ssh
	strategies["bad"] = bad
	sg := NewServiceGroupWithStrategies(InitProtocolManager(func(tracer.Event) {}, ssh, bad), strategies)

	err := sg.Reload(
		[]parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222"}},
		[]parser.BeelzebubServiceConfiguration{{Protocol: "bad", Address: ":9999"}},
	)
	require.Error(t, err)
	assert.Empty(t, ssh.initCfg.Address, "a strategy no longer in the map must not be restarted")
}

func TestConfigChanged_HashErrorCountsAsChanged(t *testing.T) {
	orig := hashConfig
	t.Cleanup(func() { hashConfig = orig })
	hashConfig = func(parser.BeelzebubServiceConfiguration) (string, error) {
		return "", errors.New("hash failure")
	}

	cfg := parser.BeelzebubServiceConfiguration{Protocol: "ssh", Address: ":2222"}
	assert.True(t, configChanged(cfg, cfg))
}
