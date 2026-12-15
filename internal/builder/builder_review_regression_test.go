package builder

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/plugins"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

// Regression tests for the scenarios raised in the PR #338 review: reload
// with an open SSH session, shutdown timing and a busy port at startup.

func reviewShortDeadline(t *testing.T, d time.Duration) {
	t.Helper()
	old := shutdownDeadline
	shutdownDeadline = d
	t.Cleanup(func() { shutdownDeadline = old })
}

func reviewLogHook(t *testing.T) *logtest.Hook {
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

func reviewHTTPConfig(addr, body string) string {
	return fmt.Sprintf("apiVersion: \"v1\"\nprotocol: \"http\"\naddress: %q\ncommands:\n  - regex: \".*\"\n    handler: %q\n", addr, body)
}

func reviewSSHConfig(addr, version, output string) string {
	return fmt.Sprintf("apiVersion: \"v1\"\nprotocol: \"ssh\"\naddress: %q\nserverVersion: %q\nserverName: \"review\"\npasswordRegex: \"^root$\"\ncommands:\n  - regex: \"^ping$\"\n    handler: %q\n", addr, version, output)
}

// reviewCloud is an httptest Cloud mock whose honeypot list can be swapped.
// served records when each version of the list was first served.
type reviewCloud struct {
	srv     *httptest.Server
	mu      sync.Mutex
	configs []string
	version int
	served  map[int]time.Time
	polls   atomic.Int32
}

func newReviewCloud(t *testing.T, configs ...string) *reviewCloud {
	c := &reviewCloud{configs: configs, served: map[int]time.Time{}}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		dtos := make([]plugins.HoneypotConfigResponseDTO, 0, len(c.configs))
		for i, cfg := range c.configs {
			dtos = append(dtos, plugins.HoneypotConfigResponseDTO{ID: fmt.Sprint(i), Config: cfg})
		}
		if _, ok := c.served[c.version]; !ok {
			c.served[c.version] = time.Now()
		}
		c.mu.Unlock()
		c.polls.Add(1)
		_ = json.NewEncoder(w).Encode(dtos)
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *reviewCloud) set(configs ...string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.configs = configs
	c.version++
	return c.version
}

func (c *reviewCloud) servedAt(version int) (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	at, ok := c.served[version]
	return at, ok
}

func newReviewCloudBuilder(url string) *Builder {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubCoreConfigurations.Core.BeelzebubCloud = parser.BeelzebubCloud{
		Enabled: true, URI: url, AuthToken: "test-token", PollingIntervalSeconds: 1,
	}
	b.traceStrategy = func(tracer.Event) {}
	return b
}

func newReviewStaticBuilder(configs ...parser.BeelzebubServiceConfiguration) *Builder {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = configs
	b.traceStrategy = func(tracer.Event) {}
	return b
}

func reviewSSHServiceConfig(t *testing.T, addr string) parser.BeelzebubServiceConfiguration {
	t.Helper()
	cfg := parser.BeelzebubServiceConfiguration{
		Protocol:      "ssh",
		Address:       addr,
		ServerVersion: "OpenSSH_review",
		ServerName:    "review",
		PasswordRegex: "^root$",
		Commands:      []parser.Command{{RegexStr: "^ping$", Handler: "pong"}},
	}
	require.NoError(t, cfg.CompileCommandRegex())
	return cfg
}

// shellSession is an interactive SSH shell kept open by a test client.
type shellSession struct {
	client  *gossh.Client
	session *gossh.Session
	stdin   io.WriteCloser
	mu      sync.Mutex
	out     bytes.Buffer
	done    chan error
}

func (s *shellSession) output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.String()
}

func openShell(t *testing.T, addr string) *shellSession {
	t.Helper()
	var client *gossh.Client
	require.Eventually(t, func() bool {
		var err error
		client, err = gossh.Dial("tcp", addr, &gossh.ClientConfig{
			User:            "root",
			Auth:            []gossh.AuthMethod{gossh.Password("root")},
			HostKeyCallback: gossh.InsecureIgnoreHostKey(),
			Timeout:         time.Second,
		})
		return err == nil
	}, 2*time.Second, 20*time.Millisecond)
	t.Cleanup(func() { _ = client.Close() })

	session, err := client.NewSession()
	require.NoError(t, err)
	stdin, err := session.StdinPipe()
	require.NoError(t, err)
	stdout, err := session.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, session.Shell())

	s := &shellSession{client: client, session: session, stdin: stdin, done: make(chan error, 1)}
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := stdout.Read(buf)
			s.mu.Lock()
			s.out.Write(buf[:n])
			s.mu.Unlock()
			if err != nil {
				break
			}
		}
		s.done <- session.Wait()
	}()
	// The prompt shows the handler is running.
	require.Eventually(t, func() bool { return strings.Contains(s.output(), "root@review") }, 2*time.Second, 10*time.Millisecond)
	return s
}

// roundTrip runs a command in the shell and waits for want in the output.
func (s *shellSession) roundTrip(t *testing.T, cmd, want string) {
	t.Helper()
	_, err := s.stdin.Write([]byte(cmd + "\r"))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return strings.Contains(s.output(), want) }, 2*time.Second, 10*time.Millisecond,
		"output so far: %q", s.output())
}

func sshBanner(addr string) string {
	conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	if err != nil {
		return ""
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	return strings.TrimSpace(line)
}

func httpBody(addr string) string {
	client := &http.Client{Timeout: 200 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get("http://" + addr + "/")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

// A Cloud change to SSH and HTTP is applied within a second of the poll that
// sees it, even with an SSH session open; the open session keeps running.
func TestReview_SSHSessionOpen_changeSSHAndHTTP_fast(t *testing.T) {
	reviewShortDeadline(t, 300*time.Millisecond)
	sshAddr, httpAddr := freeLoopbackAddr(t), freeLoopbackAddr(t)

	cloud := newReviewCloud(t,
		reviewSSHConfig(sshAddr, "OpenSSH_old", "pong-old"),
		reviewHTTPConfig(httpAddr, "body-old"))
	b := newReviewCloudBuilder(cloud.srv.URL)
	require.NoError(t, b.Run())
	t.Cleanup(func() { _ = b.Close() })

	require.Eventually(t, func() bool { return httpBody(httpAddr) == "body-old" }, 2*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return sshBanner(sshAddr) == "SSH-2.0-OpenSSH_old" }, 2*time.Second, 10*time.Millisecond)

	shell := openShell(t, sshAddr)
	shell.roundTrip(t, "ping", "pong-old")

	// Wait for the immediate poll, so the change is picked up by a later one.
	require.Eventually(t, func() bool { return cloud.polls.Load() >= 2 }, 2*time.Second, 10*time.Millisecond)
	v := cloud.set(
		reviewSSHConfig(sshAddr, "OpenSSH_new", "pong-new"),
		reviewHTTPConfig(httpAddr, "body-new"))

	var polledAt time.Time
	require.Eventually(t, func() bool {
		var ok bool
		polledAt, ok = cloud.servedAt(v)
		return ok
	}, 3*time.Second, 5*time.Millisecond, "the poller never fetched the change")

	require.Eventually(t, func() bool { return httpBody(httpAddr) == "body-new" }, 2*time.Second, 5*time.Millisecond)
	assert.Less(t, time.Since(polledAt), time.Second, "HTTP served the new body too late")

	require.Eventually(t, func() bool { return sshBanner(sshAddr) == "SSH-2.0-OpenSSH_new" }, 2*time.Second, 5*time.Millisecond)
	assert.Less(t, time.Since(polledAt), time.Second, "SSH served the new banner too late")

	// The old session still runs with the config it was opened with.
	_, err := shell.stdin.Write([]byte("ping\r"))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return strings.Count(shell.output(), "pong-old") == 2 }, 2*time.Second, 10*time.Millisecond,
		"output so far: %q", shell.output())
	assert.NotContains(t, shell.output(), "pong-new")
	select {
	case err := <-shell.done:
		t.Fatalf("old SSH session ended: %v", err)
	default:
	}
}

func TestReview_Close_noSessions_under1s(t *testing.T) {
	reviewShortDeadline(t, 300*time.Millisecond)
	sshAddr, httpAddr := freeLoopbackAddr(t), freeLoopbackAddr(t)

	cloud := newReviewCloud(t,
		reviewSSHConfig(sshAddr, "OpenSSH_review", "pong"),
		reviewHTTPConfig(httpAddr, "body"))
	b := newReviewCloudBuilder(cloud.srv.URL)
	require.NoError(t, b.Run())
	require.Eventually(t, func() bool { return httpBody(httpAddr) == "body" }, 2*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return sshBanner(sshAddr) == "SSH-2.0-OpenSSH_review" }, 2*time.Second, 10*time.Millisecond)

	start := time.Now()
	require.NoError(t, b.Close())
	assert.Less(t, time.Since(start), time.Second)

	_, err := net.DialTimeout("tcp", sshAddr, 200*time.Millisecond)
	assert.Error(t, err, "SSH listener closed")
	_, err = net.DialTimeout("tcp", httpAddr, 200*time.Millisecond)
	assert.Error(t, err, "HTTP listener closed")
}

func TestReview_Close_idleSSHSession_returnsAtDeadline(t *testing.T) {
	reviewShortDeadline(t, 300*time.Millisecond)
	addr := freeLoopbackAddr(t)

	b := newReviewStaticBuilder(reviewSSHServiceConfig(t, addr))
	require.NoError(t, b.Run())
	shell := openShell(t, addr)

	start := time.Now()
	require.NoError(t, b.Close())
	elapsed := time.Since(start)
	assert.InDelta(t, 300*time.Millisecond, elapsed, float64(250*time.Millisecond), "Close took %s", elapsed)

	select {
	case <-shell.done:
	case <-time.After(time.Second):
		t.Fatal("the idle SSH session was not closed by Close")
	}
}

func TestReview_Close_sessionEndsEarly(t *testing.T) {
	// A longer deadline here, so a return driven by the session ending is
	// clearly distinguishable from one driven by the deadline.
	reviewShortDeadline(t, 2*time.Second)
	addr := freeLoopbackAddr(t)

	b := newReviewStaticBuilder(reviewSSHServiceConfig(t, addr))
	require.NoError(t, b.Run())
	shell := openShell(t, addr)

	type closeResult struct {
		err     error
		elapsed time.Duration
	}
	closed := make(chan closeResult, 1)
	start := time.Now()
	go func() {
		err := b.Close()
		closed <- closeResult{err: err, elapsed: time.Since(start)}
	}()

	// Close is waiting for the session: the listener is closed but Close
	// has not returned.
	require.Eventually(t, func() bool {
		c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			c.Close()
		}
		return err != nil
	}, time.Second, 10*time.Millisecond)
	select {
	case r := <-closed:
		t.Fatalf("Close returned after %s with the session still open (err %v)", r.elapsed, r.err)
	default:
	}

	_, _ = shell.stdin.Write([]byte("exit\r"))
	require.NoError(t, shell.client.Close())

	select {
	case r := <-closed:
		assert.NoError(t, r.err)
		assert.Less(t, r.elapsed, time.Second, "Close waited for the deadline instead of the session")
	case <-time.After(3 * time.Second):
		t.Fatal("Close hung")
	}
}

// An HTTP service whose port is busy at startup goes pending with one error,
// is retried silently while the port stays busy, and recovers on the next
// poll once the port is free.
func TestReview_busyPortAtStartup_recoversOnNextPoll_oneErrorLog(t *testing.T) {
	reviewShortDeadline(t, 300*time.Millisecond)
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	busyAddr := holder.Addr().String()
	freeAddr := freeLoopbackAddr(t)

	hook := reviewLogHook(t)
	cloud := newReviewCloud(t,
		reviewHTTPConfig(busyAddr, "busy-body"),
		reviewHTTPConfig(freeAddr, "free-body"))
	b := newReviewCloudBuilder(cloud.srv.URL)
	require.NoError(t, b.Run())
	t.Cleanup(func() { _ = b.Close() })

	require.Eventually(t, func() bool { return httpBody(freeAddr) == "free-body" }, 2*time.Second, 10*time.Millisecond)

	// Two retries fail while the port is busy (the immediate poll and one
	// interval later).
	require.Eventually(t, func() bool { return cloud.polls.Load() >= 3 }, 3*time.Second, 10*time.Millisecond)
	require.NoError(t, holder.Close())

	require.Eventually(t, func() bool { return httpBody(busyAddr) == "busy-body" }, 3*time.Second, 10*time.Millisecond)

	var errorsForAddr, recovered, started []string
	for _, entry := range hook.AllEntries() {
		if entry.Level <= log.ErrorLevel && strings.Contains(entry.Message, busyAddr) {
			errorsForAddr = append(errorsForAddr, entry.Message)
		}
		if entry.Level == log.InfoLevel && entry.Message == fmt.Sprintf("HTTP %s recovered", busyAddr) {
			recovered = append(recovered, entry.Message)
		}
		if strings.HasPrefix(entry.Message, "Started ") {
			started = append(started, entry.Message)
		}
	}
	assert.Len(t, errorsForAddr, 1, "only the startup failure is logged as an error: %v", errorsForAddr)
	assert.Len(t, recovered, 1)
	assert.Equal(t, []string{"Started 1 of 2 service(s)"}, started)
}
