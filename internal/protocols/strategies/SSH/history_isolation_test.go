package SSH

import (
	"context"
	"regexp"
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/historystore"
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

func TestHandleSessionHistoryIsolation(t *testing.T) {
	for _, mode := range []string{"exec", "interactive"} {
		t.Run(mode, func(t *testing.T) {
			t.Cleanup(plugin.Cleanup())
			recorder := &historyRecordingPlugin{}
			plugin.Register(recorder)
			sessions := historystore.NewHistoryStore()
			a := parser.BeelzebubServiceConfiguration{
				Address: ":22", ServerName: "marco",
				Commands: []parser.Command{{Regex: regexp.MustCompile(".+"), Handler: "BELZ_TEST"}},
			}
			b := parser.BeelzebubServiceConfiguration{
				Address: ":2222", ServerName: "ubuntu",
				Commands: []parser.Command{{Regex: regexp.MustCompile(".+"), Plugin: recorder.Metadata().Name}},
			}
			run := func(cfg parser.BeelzebubServiceConfiguration, user string, commands ...string) {
				if mode == "exec" {
					for _, command := range commands {
						handleSession(&mockSession{user: user, rawCmd: command}, cfg, &mockTracer{}, sessions)
					}
				} else {
					input := ""
					for _, command := range commands {
						input += command + "\n"
					}
					handleSession(&mockSession{user: user, readBuf: []byte(input + "exit\n")}, cfg, &mockTracer{}, sessions)
				}
			}
			run(a, "root", "ls")
			run(b, "root", "one", "two")
			run(a, "root", "ls")
			run(b, "root", "three")
			run(b, "other", "four")

			one := []plugin.Message{{Role: "user", Content: "one"}, {Role: "assistant", Content: "reply"}}
			two := []plugin.Message{
				{Role: "user", Content: "one"}, {Role: "assistant", Content: "reply"},
				{Role: "user", Content: "two"}, {Role: "assistant", Content: "reply"},
			}
			require.Equal(t, [][]plugin.Message{nil, one, two, nil}, recorder.histories)
		})
	}
}
