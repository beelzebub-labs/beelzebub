package TELNET

import (
	"context"
	"regexp"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"
	"github.com/stretchr/testify/require"
)

type historyRecordingPlugin struct {
	histories [][]plugin.Message
}

func (*historyRecordingPlugin) Metadata() plugin.Metadata {
	return plugin.Metadata{Name: "test-service-history"}
}

func (p *historyRecordingPlugin) Execute(_ context.Context, req plugin.CommandRequest) (string, error) {
	p.histories = append(p.histories, append([]plugin.Message(nil), req.History...))
	return "reply", nil
}

func TestHandleTelnetConnectionHistoryIsolation(t *testing.T) {
	t.Cleanup(plugin.Cleanup())
	recorder := &historyRecordingPlugin{}
	plugin.Register(recorder)
	strategy := newTelnetStrategy()
	a := parser.BeelzebubServiceConfiguration{
		Address: ":23", ServerName: "marco", PasswordRegex: "^test$",
		Commands: []parser.Command{{Regex: regexp.MustCompile(".+"), Handler: "BELZ_TEST"}},
	}
	b := parser.BeelzebubServiceConfiguration{
		Address: ":2323", ServerName: "ubuntu", PasswordRegex: "^test$",
		Commands: []parser.Command{{Regex: regexp.MustCompile(".+"), Plugin: recorder.Metadata().Name}},
	}
	run := func(cfg parser.BeelzebubServiceConfiguration, user, commands string) {
		conn := newScriptedConn(user + "\ntest\n" + commands + "exit\n")
		handleTelnetConnection(conn, cfg, &mockTracer{}, strategy)
	}
	run(a, "root", "ls\n")
	run(b, "root", "one\ntwo\n")
	run(a, "root", "ls\n")
	run(b, "root", "three\n")
	run(b, "other", "four\n")

	one := []plugin.Message{{Role: "user", Content: "one"}, {Role: "assistant", Content: "reply"}}
	two := []plugin.Message{
		{Role: "user", Content: "one"}, {Role: "assistant", Content: "reply"},
		{Role: "user", Content: "two"}, {Role: "assistant", Content: "reply"},
	}
	require.Equal(t, [][]plugin.Message{nil, one, two, nil}, recorder.histories)
}
