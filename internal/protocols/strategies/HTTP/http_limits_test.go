package HTTP

import (
	"errors"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHTTP_Init_setsServerLimits(t *testing.T) {
	s := &HTTPStrategy{}
	cfg := parser.BeelzebubServiceConfiguration{Address: "127.0.0.1:0"}
	require.NoError(t, s.Init(cfg, &mockTracer{}))
	t.Cleanup(func() { s.Stop(cfg) })

	srv := s.servers["127.0.0.1:0"]
	assert.Equal(t, parser.HTTPReadHeaderTimeout, srv.ReadHeaderTimeout)
	assert.Equal(t, parser.HTTPReadTimeout, srv.ReadTimeout)
	assert.Equal(t, parser.HTTPIdleTimeout, srv.IdleTimeout)
	assert.Zero(t, srv.MaxHeaderBytes, "keep net/http's 1 MiB default so oversized headers are still logged")
	assert.Zero(t, srv.WriteTimeout, "a server WriteTimeout would cut slow plugin responses")
}

// A body cut short by ReadTimeout or a disconnect is still logged.
func TestBuildHTTPResponse_keepsPartialBody(t *testing.T) {
	tr := &mockTracer{}
	body := &errAfter{r: strings.NewReader("partial-payload"), err: errors.New("i/o timeout")}
	req := httptest.NewRequest("POST", "/x", body)
	_, err := buildHTTPResponse(parser.BeelzebubServiceConfiguration{}, tr,
		parser.Command{Regex: regexp.MustCompile(".*"), Handler: "ok", StatusCode: 200}, req)
	require.NoError(t, err)
	require.Len(t, tr.events, 1)
	assert.Equal(t, "partial-payload", tr.events[0].Body)
}

// errAfter yields r, then fails with err, like a body cut by ReadTimeout.
type errAfter struct {
	r   *strings.Reader
	err error
}

func (e *errAfter) Read(p []byte) (int, error) {
	n, _ := e.r.Read(p)
	if n == 0 {
		return 0, e.err
	}
	return n, nil
}
