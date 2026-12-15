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
	gocrypto_ssh "golang.org/x/crypto/ssh"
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

// The host key must exist when Init returns, so the first client after the
// ready log gets the banner without waiting for key generation in Serve.
func TestSSHStrategy_Init_HostKeyReadyBeforeServe(t *testing.T) {
	strategy := &SSHStrategy{}
	cfg := parser.BeelzebubServiceConfiguration{Address: "127.0.0.1:0"}
	require.NoError(t, strategy.Init(cfg, &mockTracer{}))
	t.Cleanup(func() { _ = strategy.StopAll(context.Background()) })

	strategy.serversMu.RLock()
	server := strategy.servers[cfg.Address]
	strategy.serversMu.RUnlock()

	require.Len(t, server.HostSigners, 1)
	assert.Equal(t, gocrypto_ssh.KeyAlgoRSA, server.HostSigners[0].PublicKey().Type())
}

// A key generation failure is reported by Init and leaves the port unbound.
func TestSSHStrategy_Init_HostKeyErrorLeavesPortFree(t *testing.T) {
	orig := generateHostKey
	t.Cleanup(func() { generateHostKey = orig })
	generateHostKey = func() (ssh.Signer, error) { return nil, errors.New("no entropy") }

	probe, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := probe.Addr().String()
	require.NoError(t, probe.Close())

	strategy := &SSHStrategy{}
	err = strategy.Init(parser.BeelzebubServiceConfiguration{Address: addr}, &mockTracer{})
	require.ErrorContains(t, err, "generating SSH host key: no entropy")

	ln, err := net.Listen("tcp", addr)
	require.NoError(t, err)
	require.NoError(t, ln.Close())
}
