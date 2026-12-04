package HTTP

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// acceptErrorListener fails every Accept with a permanent, non-closed error.
type acceptErrorListener struct {
	net.Listener
}

func (l *acceptErrorListener) Accept() (net.Conn, error) {
	return nil, errors.New("accept failure")
}

func TestHTTPStrategy_Init_ClosesOldListenerWithError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	old := &failOnCloseListener{Listener: l, closeErr: errors.New("old close error")}
	wait := expectLog(t, "error closing old HTTP listener")

	strategy := &HTTPStrategy{listeners: map[string]net.Listener{addr: old}}
	require.NoError(t, strategy.Init(parser.BeelzebubServiceConfiguration{Address: addr}, &mockTracer{}))
	wait()
	require.NoError(t, strategy.StopAll(context.Background()))
}

func TestHTTPStrategy_Init_ServeErrorIsLogged(t *testing.T) {
	orig := listenTCP
	t.Cleanup(func() { listenTCP = orig })
	listenTCP = func(network, address string) (net.Listener, error) {
		l, err := orig(network, address)
		if err != nil {
			return nil, err
		}
		return &acceptErrorListener{Listener: l}, nil
	}
	wait := expectLog(t, "error during init HTTP Protocol")

	strategy := &HTTPStrategy{}
	require.NoError(t, strategy.Init(parser.BeelzebubServiceConfiguration{Address: "127.0.0.1:0"}, &mockTracer{}))
	wait()
	require.NoError(t, strategy.StopAll(context.Background()))
}

func TestHTTPStrategy_StopAll_ListenerCloseError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	strategy := &HTTPStrategy{
		servers:   map[string]*http.Server{"a": {}},
		listeners: map[string]net.Listener{"a": &failOnCloseListener{Listener: l, closeErr: errors.New("close error")}},
	}
	err = strategy.StopAll(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "close error")
	assert.Nil(t, strategy.servers)
}

func TestHTTPStrategy_Stop_ListenerCloseError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	strategy := &HTTPStrategy{
		servers:   map[string]*http.Server{"a": {}},
		listeners: map[string]net.Listener{"a": &failOnCloseListener{Listener: l, closeErr: errors.New("close error")}},
	}
	err = strategy.Stop(parser.BeelzebubServiceConfiguration{Address: "a"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "close error")
	assert.Empty(t, strategy.servers, "a failed close still forgets the server")
	assert.Empty(t, strategy.listeners)
}

func TestHTTPStrategy_Stop_Success(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	strategy := &HTTPStrategy{
		servers:   map[string]*http.Server{"a": {}},
		listeners: map[string]net.Listener{"a": l},
	}
	require.NoError(t, strategy.Stop(parser.BeelzebubServiceConfiguration{Address: "a"}))
	assert.Empty(t, strategy.servers)
	assert.Empty(t, strategy.listeners)
}

func TestHasCatchAllCommand_SkipsInvalidRegex(t *testing.T) {
	assert.False(t, hasCatchAllCommand([]parser.Command{{RegexStr: "("}}))
	assert.True(t, hasCatchAllCommand([]parser.Command{{RegexStr: "("}, {RegexStr: ".*"}}))
}

func TestHTTPStrategy_RegistryFactory(t *testing.T) {
	group := protocols.NewServiceGroupFromRegistry(func(tracer.Event) {})
	assert.IsType(t, &HTTPStrategy{}, group.StrategyForProtocol("http"))
}

func TestRealClientAddr_XFFSkipsNonIPEntries(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "8.8.8.8, not-an-ip")
	host, port := realClientAddr(req, mustCIDRs(t, "10.0.0.0/8"))
	assert.Equal(t, "8.8.8.8", host)
	assert.Empty(t, port)
}

// writeSelfSignedPair writes a throwaway certificate and key for 127.0.0.1.
func writeSelfSignedPair(t *testing.T) (certPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	dir := t.TempDir()
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	require.NoError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600))
	return certPath, keyPath
}

func TestHTTPStrategy_Init_ServesTLS(t *testing.T) {
	certPath, keyPath := writeSelfSignedPair(t)
	strategy := &HTTPStrategy{}
	cfg := parser.BeelzebubServiceConfiguration{
		Address:         "127.0.0.1:0",
		TLSCertPath:     certPath,
		TLSKeyPath:      keyPath,
		FallbackCommand: parser.Command{Handler: "tls-ok", StatusCode: http.StatusOK},
	}
	require.NoError(t, strategy.Init(cfg, &mockTracer{}))
	t.Cleanup(func() { _ = strategy.StopAll(context.Background()) })

	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // self-signed test cert
	}
	resp, err := client.Get("https://" + strategy.listeners[cfg.Address].Addr().String() + "/")
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "tls-ok", string(body))
}
