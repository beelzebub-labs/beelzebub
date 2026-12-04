package plugins

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cloudMock serves a swappable honeypots response and counts requests.
type cloudMock struct {
	*httptest.Server
	mu       sync.Mutex
	status   int
	address  string
	requests atomic.Int32
}

func newCloudMock(t *testing.T, address string) *cloudMock {
	m := &cloudMock{status: http.StatusOK, address: address}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.requests.Add(1)
		m.mu.Lock()
		status, address := m.status, m.address
		m.mu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode([]HoneypotConfigResponseDTO{{ID: "1", Config: validSSHConfig(address)}})
	}))
	t.Cleanup(m.Close)
	return m
}

func (m *cloudMock) set(status int, address string) {
	m.mu.Lock()
	m.status, m.address = status, address
	m.mu.Unlock()
}

func (m *cloudMock) hash(t *testing.T) string {
	c := InitBeelzebubCloud(m.URL, "token", nil, 0, nil)
	defer c.Stop()
	_, h, err := c.GetHoneypotsConfigurations()
	require.NoError(t, err)
	return h
}

type changeRecorder struct {
	mu      sync.Mutex
	configs [][]parser.BeelzebubServiceConfiguration
}

func (r *changeRecorder) onChange(c []parser.BeelzebubServiceConfiguration, _ string) error {
	r.mu.Lock()
	r.configs = append(r.configs, c)
	r.mu.Unlock()
	return nil
}

func (r *changeRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.configs)
}

func TestCloud_StartPolling_detectsChangeMadeDuringStartup(t *testing.T) {
	m := newCloudMock(t, ":2221")
	h1 := m.hash(t)
	m.set(http.StatusOK, ":2222") // H2 published while services were starting

	rec := &changeRecorder{}
	c := InitBeelzebubCloud(m.URL, "token", rec.onChange, 20*time.Millisecond, nil)
	defer c.Stop()
	var polls atomic.Int32
	c.StartPolling(h1, func() { polls.Add(1) })

	require.Eventually(t, func() bool { return polls.Load() >= 3 }, 2*time.Second, 5*time.Millisecond)
	require.Equal(t, 1, rec.count())
	assert.Equal(t, ":2222", rec.configs[0][0].Address)
}

func TestCloud_StartPolling_noChangeNoCallback(t *testing.T) {
	m := newCloudMock(t, ":2221")
	h1 := m.hash(t)

	rec := &changeRecorder{}
	c := InitBeelzebubCloud(m.URL, "token", rec.onChange, 20*time.Millisecond, nil)
	defer c.Stop()
	var polls atomic.Int32
	c.StartPolling(h1, func() { polls.Add(1) })

	require.Eventually(t, func() bool { return polls.Load() >= 2 }, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, 0, rec.count())
}

func TestCloud_StartPolling_fetchErrorKeepsBaseline(t *testing.T) {
	m := newCloudMock(t, ":2222")
	h1 := m.hash(t)
	m.set(http.StatusInternalServerError, ":2222")

	rec := &changeRecorder{}
	c := InitBeelzebubCloud(m.URL, "token", rec.onChange, 20*time.Millisecond, nil)
	defer c.Stop()
	var polls atomic.Int32
	c.StartPolling(h1, func() { polls.Add(1) })

	require.Eventually(t, func() bool { return m.requests.Load() >= 3 }, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, int32(0), polls.Load(), "onPoll must not run for failed fetches")
	assert.Equal(t, 0, rec.count())

	m.set(http.StatusOK, ":2223")
	require.Eventually(t, func() bool { return rec.count() == 1 && polls.Load() >= 1 }, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, ":2223", rec.configs[0][0].Address)
}

func TestCloud_StartPolling_noopWithoutOnChange(t *testing.T) {
	m := newCloudMock(t, ":2222")
	c := InitBeelzebubCloud(m.URL, "token", nil, 10*time.Millisecond, nil)
	defer c.Stop()
	c.StartPolling("", func() { t.Error("onPoll must not run without onChange") })
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, int32(0), m.requests.Load())
}

func TestCloud_InitDoesNotPoll(t *testing.T) {
	m := newCloudMock(t, ":2222")
	rec := &changeRecorder{}
	c := InitBeelzebubCloud(m.URL, "token", rec.onChange, 10*time.Millisecond, nil)
	defer c.Stop()

	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, int32(0), m.requests.Load())
}
