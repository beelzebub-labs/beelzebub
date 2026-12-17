package TCP

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/plugins"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- fakes -----------------------------------------------------------------

type readStep struct {
	data []byte
	err  error
}

// fakeConn is an in-memory net.Conn driven by a script of Read results. Once
// the script is exhausted every Read returns io.EOF.
type fakeConn struct {
	mu                 sync.Mutex
	reads              []readStep
	written            bytes.Buffer
	writeErr           error
	setDeadlineErr     error
	setReadDeadlineErr []error // consumed one per call; nil once exhausted
	closed             bool
}

func (c *fakeConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.reads) == 0 {
		return 0, io.EOF
	}
	step := c.reads[0]
	c.reads = c.reads[1:]
	return copy(p, step.data), step.err
}

func (c *fakeConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writeErr != nil {
		return 0, c.writeErr
	}
	return c.written.Write(p)
}

func (c *fakeConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *fakeConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *fakeConn) LocalAddr() net.Addr                { return scriptedAddr("127.0.0.1:1") }
func (c *fakeConn) RemoteAddr() net.Addr               { return scriptedAddr("127.0.0.1:40000") }
func (c *fakeConn) SetDeadline(time.Time) error        { return c.setDeadlineErr }
func (c *fakeConn) SetWriteDeadline(t time.Time) error { return nil }

func (c *fakeConn) SetReadDeadline(time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.setReadDeadlineErr) == 0 {
		return nil
	}
	err := c.setReadDeadlineErr[0]
	c.setReadDeadlineErr = c.setReadDeadlineErr[1:]
	return err
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

type panicTracer struct{}

func (panicTracer) TraceEvent(tracer.Event) { panic("tracer panic") }

// closeErrListener wraps a real listener: Close closes it but reports
// closeErr, and accepted connections report connCloseErr on Close.
type closeErrListener struct {
	net.Listener
	closeErr     error
	connCloseErr error
}

func (l *closeErrListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil || l.connCloseErr == nil {
		return c, err
	}
	return &closeErrConn{Conn: c, err: l.connCloseErr}, nil
}

func (l *closeErrListener) Close() error {
	_ = l.Listener.Close()
	return l.closeErr
}

type closeErrConn struct {
	net.Conn
	err error
}

func (c *closeErrConn) Close() error {
	_ = c.Conn.Close()
	return c.err
}

func withListener(t *testing.T, wrap func(net.Listener) net.Listener) {
	t.Helper()
	orig := listenTCP
	t.Cleanup(func() { listenTCP = orig })
	listenTCP = func(network, address string) (net.Listener, error) {
		l, err := orig(network, address)
		if err != nil {
			return nil, err
		}
		return wrap(l), nil
	}
}

func listenerAddr(t *testing.T, s *TCPStrategy) string {
	t.Helper()
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	require.Len(t, s.listeners, 1)
	return s.listeners[0].Addr().String()
}

var nonMatching = []parser.Command{{Regex: regexp.MustCompile(`^zzz$`)}}

// --- writeAll / applyPatches -----------------------------------------------

func TestWriteAll_PropagatesWriteError(t *testing.T) {
	err := writeAll(writerFunc(func([]byte) (int, error) { return 0, errors.New("boom") }), []byte("x"))
	assert.EqualError(t, err, "boom")
}

func TestWriteAll_ZeroByteWriteIsShortWrite(t *testing.T) {
	err := writeAll(writerFunc(func([]byte) (int, error) { return 0, nil }), []byte("x"))
	assert.ErrorIs(t, err, io.ErrShortWrite)
}

func TestApplyPatches_RandomReadFailureKeepsBytes(t *testing.T) {
	orig := randRead
	t.Cleanup(func() { randRead = orig })
	randRead = func([]byte) (int, error) { return 0, errors.New("entropy failure") }

	out := applyPatches([]byte{1, 2, 3, 4}, []parser.Patch{{Type: "random", Offset: 0, Length: 4}})
	assert.Equal(t, []byte{1, 2, 3, 4}, out)
}

// --- TLS certificate state ---------------------------------------------------

func TestTLSCertificateState_CurrentWithoutCertificate(t *testing.T) {
	var nilState *tlsCertificateState
	assert.Nil(t, nilState.current())
	assert.Nil(t, (&tlsCertificateState{}).current())
}

func TestTLSCertificateState_ExpiredCertReloadFailure(t *testing.T) {
	state := &tlsCertificateState{
		cert:     &tls.Certificate{Leaf: &x509.Certificate{NotAfter: time.Now().Add(-time.Hour)}},
		certPath: "/nonexistent/cert.pem",
		keyPath:  "/nonexistent/key.pem",
	}
	assert.Nil(t, state.current())
}

func TestNewTLSCertificateState_LoadError(t *testing.T) {
	_, err := newTLSCertificateState(parser.BeelzebubServiceConfiguration{
		TLSCertPath: "/nonexistent/cert.pem",
		TLSKeyPath:  "/nonexistent/key.pem",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "loading TLS certificate and key")
}

func TestLoadTLSKeyPair_EmptyChain(t *testing.T) {
	orig := loadX509KeyPair
	t.Cleanup(func() { loadX509KeyPair = orig })
	loadX509KeyPair = func(string, string) (tls.Certificate, error) { return tls.Certificate{}, nil }

	_, err := loadTLSKeyPair("c", "k")
	assert.ErrorContains(t, err, "certificate chain is empty")
}

func TestLoadTLSKeyPair_UnparsableLeaf(t *testing.T) {
	orig := loadX509KeyPair
	t.Cleanup(func() { loadX509KeyPair = orig })
	loadX509KeyPair = func(string, string) (tls.Certificate, error) {
		return tls.Certificate{Certificate: [][]byte{{0x01}}}, nil
	}

	_, err := loadTLSKeyPair("c", "k")
	assert.ErrorContains(t, err, "parsing TLS leaf certificate")
}

func TestGenerateSelfSignedCert_IPCommonName(t *testing.T) {
	cert, err := generateSelfSignedCert("127.0.0.1")
	require.NoError(t, err)
	require.Len(t, cert.Leaf.IPAddresses, 1)
	assert.True(t, cert.Leaf.IPAddresses[0].Equal(net.ParseIP("127.0.0.1")))
	assert.Empty(t, cert.Leaf.DNSNames)
}

func TestGenerateSelfSignedCert_Failures(t *testing.T) {
	failure := errors.New("injected failure")
	cases := map[string]func(){
		"key": func() {
			generateECDSAKey = func(elliptic.Curve, io.Reader) (*ecdsa.PrivateKey, error) { return nil, failure }
		},
		"serial": func() {
			randInt = func(io.Reader, *big.Int) (*big.Int, error) { return nil, failure }
		},
		"create": func() {
			createCertificate = func(io.Reader, *x509.Certificate, *x509.Certificate, any, any) ([]byte, error) {
				return nil, failure
			}
		},
		"parse": func() {
			parseCertificate = func([]byte) (*x509.Certificate, error) { return nil, failure }
		},
	}
	for name, inject := range cases {
		t.Run(name, func(t *testing.T) {
			origKey, origInt, origCreate, origParse := generateECDSAKey, randInt, createCertificate, parseCertificate
			t.Cleanup(func() {
				generateECDSAKey, randInt, createCertificate, parseCertificate = origKey, origInt, origCreate, origParse
			})
			inject()
			cert, err := generateSelfSignedCert("svc.local")
			assert.Nil(t, cert)
			assert.ErrorIs(t, err, failure)
		})
	}
}

func TestTCPStrategy_Init_TLSCertificateError(t *testing.T) {
	s := &TCPStrategy{}
	err := s.Init(parser.BeelzebubServiceConfiguration{
		Address:     "127.0.0.1:0",
		TLSCertPath: "/only/cert.pem",
		Commands:    []parser.Command{{Regex: regexp.MustCompile(`x`), TLSUpgrade: true}},
	}, &mockTracer{})
	assert.ErrorContains(t, err, "initializing TCP TLS certificate")
}

func TestHandleTCPConnection_LegacyWrapperClosesOnTLSStateError(t *testing.T) {
	conn := &fakeConn{}
	mt := &mockTracer{}
	handleTCPConnection(conn, parser.BeelzebubServiceConfiguration{
		TLSCertPath: "/only/cert.pem",
		Commands:    []parser.Command{{Regex: regexp.MustCompile(`x`), TLSUpgrade: true}},
	}, mt, newStrategyWithSessions())
	assert.True(t, conn.isClosed())
	assert.Empty(t, mt.snapshot())
}

func TestHandleTCPConnection_LegacyWrapperBuildsTLSState(t *testing.T) {
	conn := &fakeConn{reads: []readStep{{data: []byte("hi")}}}
	mt := &mockTracer{}
	handleTCPConnection(conn, parser.BeelzebubServiceConfiguration{
		Commands: []parser.Command{
			{Regex: regexp.MustCompile(`^STARTTLS$`), TLSUpgrade: true},
			{Regex: regexp.MustCompile(`^hi$`), Handler: "hello"},
		},
	}, mt, newStrategyWithSessions())
	assert.Equal(t, "hello", conn.written.String())
	assert.True(t, conn.isClosed())
}

// --- lifecycle -----------------------------------------------------------------

func TestTCPStrategy_Init_RecoversHandlerPanic(t *testing.T) {
	s := &TCPStrategy{}
	require.NoError(t, s.Init(parser.BeelzebubServiceConfiguration{
		Address:  "127.0.0.1:0",
		Commands: nonMatching,
	}, panicTracer{}))
	wait := expectLog(t, "panic in TCP handler")

	conn, err := net.Dial("tcp", listenerAddr(t, s))
	require.NoError(t, err)
	defer conn.Close()
	wait()
	require.NoError(t, s.StopAll(context.Background()))
}

func TestTCPStrategy_Stop_ListenerAlreadyClosed(t *testing.T) {
	withListener(t, func(l net.Listener) net.Listener {
		return &closeErrListener{Listener: l, closeErr: fmt.Errorf("wrapped: %w", net.ErrClosed)}
	})
	s := &TCPStrategy{}
	cfg := parser.BeelzebubServiceConfiguration{Address: "127.0.0.1:0"}
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	assert.NoError(t, s.Stop(cfg))
	require.NoError(t, s.StopAll(context.Background()))
}

func TestTCPStrategy_StopAll_ReportsListenerAndConnCloseErrors(t *testing.T) {
	withListener(t, func(l net.Listener) net.Listener {
		return &closeErrListener{
			Listener:     l,
			closeErr:     errors.New("listener close failure"),
			connCloseErr: errors.New("conn close failure"),
		}
	})
	s := &TCPStrategy{}
	require.NoError(t, s.Init(parser.BeelzebubServiceConfiguration{
		Address:  "127.0.0.1:0",
		Banner:   "hello",
		Commands: nonMatching,
	}, &mockTracer{}))

	conn, err := net.Dial("tcp", listenerAddr(t, s))
	require.NoError(t, err)
	defer conn.Close()
	// Reading the banner proves the connection is tracked as active.
	banner := make([]byte, len("hello\n"))
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, err = io.ReadFull(conn, banner)
	require.NoError(t, err)

	err = s.StopAll(expiredCtx())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "listener close failure")
	assert.Contains(t, err.Error(), "conn close failure")
}

// --- connection handling -------------------------------------------------------

func TestHandleTCPConnection_SetDeadlineFailureIsTolerated(t *testing.T) {
	conn := &fakeConn{setDeadlineErr: errors.New("deadline failure"), reads: []readStep{{data: []byte("hi")}}}
	mt := &mockTracer{}
	handleTCPConnectionWithState(conn, parser.BeelzebubServiceConfiguration{DeadlineTimeoutSeconds: 1}, mt, newStrategyWithSessions(), nil, context.Background())
	events := mt.snapshot()
	require.Len(t, events, 1)
	assert.Equal(t, "hi", events[0].Command)
}

func TestHandleTCPConnection_BannerWriteFailure(t *testing.T) {
	conn := &fakeConn{writeErr: errors.New("write failure")}
	mt := &mockTracer{}
	handleTCPConnectionWithState(conn, parser.BeelzebubServiceConfiguration{Banner: "hello"}, mt, newStrategyWithSessions(), nil, context.Background())
	assert.Empty(t, mt.snapshot())
	assert.True(t, conn.isClosed())
}

func TestHandleTCPConnection_ResponseWriteFailure(t *testing.T) {
	conn := &fakeConn{writeErr: errors.New("write failure"), reads: []readStep{{data: []byte("hi")}}}
	mt := &mockTracer{}
	handleTCPConnectionWithState(conn, parser.BeelzebubServiceConfiguration{
		Commands: []parser.Command{{Regex: regexp.MustCompile(`^hi$`), Handler: "x"}},
	}, mt, newStrategyWithSessions(), nil, context.Background())
	for _, e := range mt.snapshot() {
		assert.NotEqual(t, "TCP Session Interaction", e.Msg, "the interaction is not traced when the response cannot be written")
	}
}

func TestHandleTCPConnection_TLSUpgradeWithoutCertificateCloses(t *testing.T) {
	conn := &fakeConn{reads: []readStep{{data: []byte("STARTTLS")}, {data: []byte("more")}}}
	mt := &mockTracer{}
	handleTCPConnectionWithState(conn, parser.BeelzebubServiceConfiguration{
		Commands: []parser.Command{{Regex: regexp.MustCompile(`^STARTTLS$`), Handler: "GO", TLSUpgrade: true}},
	}, mt, newStrategyWithSessions(), nil, context.Background())
	assert.Equal(t, "GO", conn.written.String())
	assert.True(t, conn.isClosed())
	assert.Len(t, conn.reads, 1, "nothing is read after a failed upgrade")
}

func TestUpgradeTLS_SetDeadlineFailureIsTolerated(t *testing.T) {
	state, err := newTLSCertificateState(parser.BeelzebubServiceConfiguration{ServerName: "svc.local"})
	require.NoError(t, err)
	s := &tcpSession{tlsState: state, cutoff: time.Now().Add(time.Second)}
	upgraded, ok := s.upgradeTLS(&fakeConn{setDeadlineErr: errors.New("deadline failure")})
	assert.False(t, ok, "the handshake fails on a connection that only returns EOF")
	assert.Nil(t, upgraded)
}

func TestTCPConnection_TLSFramingAppliesAfterUpgrade(t *testing.T) {
	addr, _ := startCfg(t, parser.BeelzebubServiceConfiguration{
		ServerName: "svc.local",
		Commands: []parser.Command{
			{
				Regex:      regexp.MustCompile(`^STARTTLS$`),
				Handler:    "GO",
				TLSUpgrade: true,
				TLSFraming: &parser.Framing{Mode: "fixed", FixedSize: 4},
			},
			{Regex: regexp.MustCompile(`^ping$`), Handler: "pong"},
		},
	})
	conn, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))

	_, err = conn.Write([]byte("STARTTLS\n"))
	require.NoError(t, err)
	reply := make([]byte, 2)
	_, err = io.ReadFull(conn, reply)
	require.NoError(t, err)
	require.Equal(t, "GO", string(reply))

	tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // self-signed honeypot cert
	require.NoError(t, tlsConn.Handshake())
	// "pingpong" is two fixed 4-byte frames; only the first matches a command.
	_, err = tlsConn.Write([]byte("pingpong"))
	require.NoError(t, err)
	_, err = io.ReadFull(tlsConn, make([]byte, 4))
	require.NoError(t, err)
}

func TestTCPSession_LoadHistoryTruncates(t *testing.T) {
	strategy := newStrategyWithSessions()
	strategy.Sessions.Append("key",
		plugins.Message{Role: "user", Content: "1"},
		plugins.Message{Role: "assistant", Content: "2"},
		plugins.Message{Role: "user", Content: "3"},
	)
	s := &tcpSession{strategy: strategy, sessionKey: "key", servConf: parser.BeelzebubServiceConfiguration{MaxHistory: 2}}
	history := s.loadHistory()
	require.Len(t, history, 2)
	assert.Equal(t, "2", history[0].Content)
	assert.Equal(t, "3", history[1].Content)
}

func TestTCPSession_HandleMatchWithoutContext(t *testing.T) {
	s := &tcpSession{strategy: newStrategyWithSessions(), sessionKey: "key"}

	_, out, _ := s.handleMatch(parser.Command{Plugin: "MockTCPPlugin"}, []byte("x"), "x", "", nil)
	assert.Equal(t, "plugin-output", string(out))

	ev, out, _ := s.handleMatch(parser.Command{Plugin: "not-a-registered-plugin", Handler: "fallback"}, []byte("x"), "x", "", nil)
	assert.Equal(t, "fallback", string(out))
	assert.Equal(t, "fallback", ev.CommandOutput)
}

func TestTCPSession_HandleMatchSeverity(t *testing.T) {
	s := &tcpSession{strategy: newStrategyWithSessions(), sessionKey: "key"}

	ev, _, _ := s.handleMatch(parser.Command{Handler: "pong", Name: "ping", Severity: parser.SeverityMedium}, []byte("ping"), "ping", "", nil)
	assert.Equal(t, "ping", ev.Handler)
	assert.Equal(t, parser.SeverityMedium, ev.Severity)

	ev, _, _ = s.handleMatch(parser.Command{Handler: "pong", Name: "ping"}, []byte("ping"), "ping", "", nil)
	assert.Empty(t, ev.Severity)
}

// --- framing -------------------------------------------------------------------

func TestValidFraming_NilAndUnknownMode(t *testing.T) {
	assert.False(t, validFraming(nil))
	assert.False(t, validFraming(&parser.Framing{Mode: "bogus"}))
}

func TestFramedReader_InvalidAndTruncatedFrames(t *testing.T) {
	cases := []struct {
		name    string
		framing *parser.Framing
		data    []byte
		wantErr error
	}{
		{"length exceeds max minus header", &parser.Framing{LengthSize: 3, HeaderSize: 3, BigEndian: true}, []byte{0x0F, 0xFF, 0xFF}, errInvalidFrame},
		{"length-prefix truncated payload", &parser.Framing{LengthSize: 1, HeaderSize: 1}, []byte{0x05, 'a'}, io.EOF},
		{"varint truncated length", &parser.Framing{Mode: "varint-length-prefix", MaxLengthBytes: 2}, []byte{0x80}, io.EOF},
		{"varint part overflow", &parser.Framing{Mode: "varint-length-prefix", MaxLengthBytes: 4}, []byte{0xFF, 0xFF, 0x7F}, errInvalidFrame},
		{"varint value exceeds max", &parser.Framing{Mode: "varint-length-prefix", MaxLengthBytes: 4}, []byte{0xFF, 0xFF, 0x3F}, errInvalidFrame},
		{"varint truncated payload", &parser.Framing{Mode: "varint-length-prefix", MaxLengthBytes: 2}, []byte{0x05, 'a'}, io.EOF},
		{"ber single byte", &parser.Framing{Mode: "ber"}, []byte{0x30}, io.EOF},
		{"ber truncated long length", &parser.Framing{Mode: "ber"}, []byte{0x30, 0x82, 0x01}, io.EOF},
		{"ber length overflow", &parser.Framing{Mode: "ber"}, []byte{0x30, 0x84, 0xFF, 0xFF, 0xFF, 0xFF}, errInvalidFrame},
		{"ber total exceeds max", &parser.Framing{Mode: "ber"}, []byte{0x30, 0x83, 0x10, 0x00, 0x00}, errInvalidFrame},
		{"ber truncated content", &parser.Framing{Mode: "ber"}, []byte{0x30, 0x05, 'a'}, io.EOF},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &connReader{conn: &fakeConn{reads: []readStep{{data: tc.data}}}, framing: tc.framing}
			msg, err := r.nextMessage(nil)
			assert.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.data, msg, "buffered bytes are returned for telemetry")
		})
	}
}

func TestVarintReader_ZeroMaxLengthBytes(t *testing.T) {
	r := &connReader{conn: &fakeConn{}, framing: &parser.Framing{Mode: "varint-length-prefix"}}
	_, err := r.nextVarintLengthFrame()
	assert.ErrorIs(t, err, errInvalidFrame)
}

func TestOpportunisticReader_EdgeCases(t *testing.T) {
	timeout := os.ErrDeadlineExceeded
	big := bytes.Repeat([]byte{'a'}, maxOpportunisticBufferSize)
	cases := []struct {
		name     string
		buf      []byte
		cutoff   time.Time
		reads    []readStep
		deadline []error
		wantMsg  string
		wantErr  error
	}{
		{
			name:    "grace clamped to cutoff, then cutoff timeout",
			cutoff:  time.Now().Add(time.Millisecond),
			reads:   []readStep{{data: []byte("a")}, {err: timeout}, {err: timeout}},
			wantMsg: "a",
			wantErr: timeout,
		},
		{
			name:    "data with error after grace timeout",
			reads:   []readStep{{data: []byte("a")}, {err: timeout}, {data: []byte("b"), err: io.EOF}},
			wantMsg: "ab",
		},
		{
			name:    "EOF after grace timeout",
			reads:   []readStep{{data: []byte("a")}, {err: timeout}, {err: io.EOF}},
			wantMsg: "a",
		},
		{
			name:    "data with EOF during grace",
			reads:   []readStep{{data: []byte("a")}, {data: []byte("b"), err: io.EOF}},
			wantMsg: "ab",
		},
		{
			name:     "deadline restore failure",
			reads:    []readStep{{data: []byte("a")}, {data: []byte("b")}},
			deadline: []error{nil, errors.New("restore failure")},
			wantMsg:  "ab",
			wantErr:  errors.New("restore failure"),
		},
		{
			name:    "grace read crosses the buffer limit",
			buf:     big,
			reads:   []readStep{{data: []byte("b")}},
			wantErr: errOpportunisticBufferExceeded,
		},
		{
			name:    "blocking read crosses the buffer limit",
			buf:     big,
			reads:   []readStep{{err: timeout}, {data: []byte("b")}},
			wantErr: errOpportunisticBufferExceeded,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeConn{reads: tc.reads, setReadDeadlineErr: tc.deadline}
			r := &connReader{conn: conn, cutoff: tc.cutoff, buf: append([]byte(nil), tc.buf...)}
			msg, err := r.nextMessage(nonMatching)
			if tc.wantErr == nil {
				assert.NoError(t, err)
			} else if errors.Is(tc.wantErr, timeout) || errors.Is(tc.wantErr, errOpportunisticBufferExceeded) {
				assert.ErrorIs(t, err, tc.wantErr)
			} else {
				assert.EqualError(t, err, tc.wantErr.Error())
			}
			if tc.wantErr != errOpportunisticBufferExceeded {
				assert.Equal(t, tc.wantMsg, string(msg))
			}
		})
	}
}

// --- wire plugins --------------------------------------------------------------

func TestRunWirePlugins_SkipsUnknownPlugin(t *testing.T) {
	exchange := &plugin.WireContext{Response: []byte("unchanged")}
	runWirePlugins(context.Background(), []string{"not-a-registered-wire-plugin"}, exchange)
	assert.Equal(t, "unchanged", string(exchange.Response))
}

func TestCloseWireSessions_SkipsUnknownAndNonCloser(t *testing.T) {
	const name = "tcp-wire-coverage-non-closer"
	if _, ok := plugin.Get(name); !ok {
		plugin.Register(&testWirePlugin{name: name})
	}
	assert.NotPanics(t, func() {
		closeWireSessions(context.Background(), "conn", []string{"not-a-registered-wire-plugin", name})
	})
}

func TestInvokeWireSessionClose_ErrorAndPanicAreContained(t *testing.T) {
	failing := &testSessionWirePlugin{testWirePlugin: &testWirePlugin{onClose: func(string) error { return errors.New("close failure") }}}
	wait := expectLog(t, "session close failed")
	invokeWireSessionClose(context.Background(), "failing", failing, "conn")
	wait()

	panicking := &testSessionWirePlugin{testWirePlugin: &testWirePlugin{onClose: func(string) error { panic("close panic") }}}
	waitPanic := expectLog(t, "session close panicked")
	assert.NotPanics(t, func() { invokeWireSessionClose(context.Background(), "panicking", panicking, "conn") })
	waitPanic()
}

func TestVNCWirePlugin_ResponseWithoutUsableChallenge(t *testing.T) {
	response := bytes.Repeat([]byte{0xAA}, 16)
	cases := map[string]struct {
		stored  any
		request []byte
	}{
		"short request":       {stored: bytes.Repeat([]byte{1}, 16), request: []byte{1, 2}},
		"no stored challenge": {request: response},
		"stored value not []byte": {
			stored:  "not-bytes",
			request: response,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := &vncWirePlugin{}
			if tc.stored != nil {
				p.challenges.Store("conn", tc.stored)
			}
			ctx := &plugin.WireContext{ConnID: "conn", Command: plugin.WireCommand{Name: vncResponseHandler}, Request: tc.request}
			require.NoError(t, p.OnExchange(context.Background(), ctx))
			assert.Nil(t, ctx.Metadata)
		})
	}
}
