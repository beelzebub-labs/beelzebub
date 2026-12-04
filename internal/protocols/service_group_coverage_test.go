package protocols

import (
	"errors"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServiceGroup_Reload_StopErrorIsLoggedAndReloadContinues(t *testing.T) {
	ssh := &mockStrategy{stopErr: errors.New("stop failure")}
	sg := NewServiceGroupWithStrategies(
		InitProtocolManager(func(tracer.Event) {}, ssh),
		map[string]ServiceStrategy{"ssh": ssh},
	)
	old := []parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222", Description: "old"}}
	_, err := sg.InitServices(old)
	require.NoError(t, err)

	sg.Reload(old, []parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222", Description: "new"}})
	assert.Equal(t, "new", ssh.initCfg.Description)
	assert.Equal(t, "new", sg.running["ssh::2222"].Description)
}

// The strategy map belongs to the caller of NewServiceGroupWithStrategies. A
// running service whose strategy was dropped from it cannot be stopped; a
// reload that removes it forgets it instead of calling Stop on nil.
func TestServiceGroup_Reload_RemovedServiceWithoutStrategyIsForgotten(t *testing.T) {
	ssh := &mockStrategy{}
	strategies := map[string]ServiceStrategy{"ssh": ssh}
	sg := NewServiceGroupWithStrategies(InitProtocolManager(func(tracer.Event) {}, ssh), strategies)
	old := []parser.BeelzebubServiceConfiguration{{Protocol: "ssh", Address: ":2222"}}
	_, err := sg.InitServices(old)
	require.NoError(t, err)

	delete(strategies, "ssh")
	require.NotPanics(t, func() { sg.Reload(old, nil) })
	assert.Empty(t, ssh.stops)
	assert.Empty(t, sg.running)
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
