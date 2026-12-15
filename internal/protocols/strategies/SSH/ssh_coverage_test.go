package SSH

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/gliderlabs/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Serve failure before the first Accept (e.g. host-key generation failing)
// must still release Stop, which waits for the server to become ready, and
// must be logged as an init error.
func TestSSHStrategy_Init_ServeFailsBeforeAccept(t *testing.T) {
	orig := serveSSH
	t.Cleanup(func() { serveSSH = orig })
	serveSSH = func(_ *ssh.Server, l net.Listener) error {
		l.Close()
		return errors.New("host key failure")
	}
	wait := expectLog(t, "error during init SSH Protocol")

	strategy := &SSHStrategy{}
	cfg := parser.BeelzebubServiceConfiguration{Address: "127.0.0.1:0"}
	require.NoError(t, strategy.Init(cfg, &mockTracer{}))
	wait()
	require.NoError(t, strategy.Stop(cfg))
	require.NoError(t, strategy.StopAll(context.Background()))
}

func TestSSHStrategy_RegistryFactory(t *testing.T) {
	group := protocols.NewServiceGroupFromRegistry(func(tracer.Event) {})
	assert.IsType(t, &SSHStrategy{}, group.StrategyForProtocol("ssh"))
}
