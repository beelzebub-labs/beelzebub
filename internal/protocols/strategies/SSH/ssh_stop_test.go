package SSH

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/gliderlabs/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gocrypto_ssh "golang.org/x/crypto/ssh"
)

func stopTestConfig(addr, version string) parser.BeelzebubServiceConfiguration {
	return parser.BeelzebubServiceConfiguration{
		Address:                addr,
		ServerVersion:          version,
		DeadlineTimeoutSeconds: 30,
		PasswordRegex:          ".*",
	}
}

// dialSession logs in and opens a session, which proves the server tracks
// the connection. It returns the client and a channel closed when the
// connection ends.
func dialSession(t *testing.T, addr string) (*gocrypto_ssh.Client, <-chan struct{}) {
	t.Helper()
	client, err := gocrypto_ssh.Dial("tcp", addr, &gocrypto_ssh.ClientConfig{
		User:            "root",
		Auth:            []gocrypto_ssh.AuthMethod{gocrypto_ssh.Password("root")},
		HostKeyCallback: gocrypto_ssh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { client.Close() })
	_, err = client.NewSession()
	require.NoError(t, err)
	done := make(chan struct{})
	go func() {
		client.Wait()
		close(done)
	}()
	return client, done
}

func sshAddr(t *testing.T, s *SSHStrategy, key string) string {
	t.Helper()
	s.serversMu.RLock()
	defer s.serversMu.RUnlock()
	l, ok := s.listeners[key]
	require.True(t, ok)
	return l.Addr().String()
}

func assertSSHOpen(t *testing.T, client *gocrypto_ssh.Client) {
	t.Helper()
	_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
	require.NoError(t, err, "connection should still be open")
}

func assertSSHClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("connection should be closed")
	}
}

func TestSSH_StopThenInitSameAddress_withOpenSession(t *testing.T) {
	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	s := &SSHStrategy{}
	require.NoError(t, s.Init(stopTestConfig(addr, "old"), &mockTracer{}))
	oldClient, _ := dialSession(t, addr)
	require.Equal(t, "SSH-2.0-old", string(oldClient.ServerVersion()))

	start := time.Now()
	require.NoError(t, s.Stop(stopTestConfig(addr, "old")))
	assert.Less(t, time.Since(start), 200*time.Millisecond, "Stop must not wait for open sessions")

	start = time.Now()
	require.NoError(t, s.Init(stopTestConfig(addr, "new"), &mockTracer{}))
	assert.Less(t, time.Since(start), 200*time.Millisecond)

	newClient, _ := dialSession(t, addr)
	assert.Equal(t, "SSH-2.0-new", string(newClient.ServerVersion()))
	assertSSHOpen(t, oldClient)

	oldClient.Close()
	newClient.Close()
	require.NoError(t, s.StopAll(context.Background()))
}

func TestSSH_StopAll_forceClosesAtDeadline(t *testing.T) {
	s := &SSHStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "test"), &mockTracer{}))
	_, done := dialSession(t, sshAddr(t, s, "127.0.0.1:0"))

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx), "a forced close at the deadline is not an error")
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed, 150*time.Millisecond)
	assert.Less(t, elapsed, 400*time.Millisecond)
	assertSSHClosed(t, done)
}

func TestSSH_StopAll_returnsEarlyWhenSessionEnds(t *testing.T) {
	s := &SSHStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "test"), &mockTracer{}))
	client, _ := dialSession(t, sshAddr(t, s, "127.0.0.1:0"))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	timer := time.AfterFunc(50*time.Millisecond, func() { client.Close() })
	defer timer.Stop()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestSSH_StopAll_noSessionsImmediate(t *testing.T) {
	s := &SSHStrategy{}
	require.NoError(t, s.Init(stopTestConfig("127.0.0.1:0", "test"), &mockTracer{}))
	// Host-key generation happens before the first Accept; wait for it so the
	// timing below measures StopAll only.
	s.serversMu.RLock()
	ready := s.serverReady["127.0.0.1:0"]
	s.serversMu.RUnlock()
	<-ready

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	require.NoError(t, s.StopAll(ctx))
	assert.Less(t, time.Since(start), 100*time.Millisecond)
}

func TestSSH_StopAll_forceClosesDrainingSession(t *testing.T) {
	s := &SSHStrategy{}
	cfg := stopTestConfig("127.0.0.1:0", "test")
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	_, done := dialSession(t, sshAddr(t, s, cfg.Address))
	require.NoError(t, s.Stop(cfg))

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	require.NoError(t, s.StopAll(ctx))
	assertSSHClosed(t, done)
}

// Shutdown closing a listener that is already closed is not an error.
func TestSSH_StopAll_listenerClosedTwice(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	closed := &failOnCloseListener{Listener: l, closeErr: fmt.Errorf("wrapped: %w", net.ErrClosed)}
	server := &ssh.Server{Handler: func(ssh.Session) {}}
	ready := make(chan struct{})
	served := make(chan struct{})
	go func() {
		defer close(served)
		server.Serve(&readyListener{Listener: closed, ready: ready, readyOnce: &sync.Once{}})
	}()

	s := &SSHStrategy{
		servers:     map[string]*ssh.Server{"a": server},
		serverReady: map[string]<-chan struct{}{"a": ready},
	}
	require.NoError(t, s.StopAll(context.Background()))
	<-served
}
