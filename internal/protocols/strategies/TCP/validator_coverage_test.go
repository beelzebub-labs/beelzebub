package TCP

import (
	"testing"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/stretchr/testify/assert"
)

// These configurations are rejected by the JSON schema before the Go validator
// runs, so they are exercised here by calling the validator directly.

func validationMessages(issues []parser.ValidationIssue) []string {
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		messages = append(messages, issue.Message)
	}
	return messages
}

func TestTCPValidator_SchemaBlockedConfigurations(t *testing.T) {
	cases := map[string]struct {
		config parser.BeelzebubServiceConfiguration
		want   string
		level  string
	}{
		"invalid wire encoding": {
			config: parser.BeelzebubServiceConfiguration{WireEncoding: "utf16"},
			want:   `wireEncoding "utf16" is invalid, valid: utf8, latin1`,
			level:  parser.LevelError,
		},
		"tlsFraming without tlsUpgrade": {
			config: parser.BeelzebubServiceConfiguration{Commands: []parser.Command{{TLSFraming: &parser.Framing{Mode: "ber"}}}},
			want:   "command[0] declares tlsFraming without tlsUpgrade",
			level:  parser.LevelError,
		},
		"tlsUpgrade with closeAfter": {
			config: parser.BeelzebubServiceConfiguration{Commands: []parser.Command{{TLSUpgrade: true, CloseAfter: true}}},
			want:   "command[0] enables tlsUpgrade and closeAfter; the TLS connection will close immediately after the handshake",
			level:  parser.LevelWarning,
		},
		"patch with empty type": {
			config: parser.BeelzebubServiceConfiguration{Commands: []parser.Command{{Patches: []parser.Patch{{Type: " "}}}}},
			want:   "command[0].patches[0] has empty type",
			level:  parser.LevelError,
		},
		"patch with negative offset": {
			config: parser.BeelzebubServiceConfiguration{Commands: []parser.Command{{Patches: []parser.Patch{{Type: "random", Offset: -1}}}}},
			want:   "command[0].patches[0] has a negative offset or length",
			level:  parser.LevelError,
		},
		"invalid fixed size": {
			config: parser.BeelzebubServiceConfiguration{Framing: &parser.Framing{Mode: "fixed"}},
			want:   "framing fixedSize is invalid",
			level:  parser.LevelError,
		},
		"invalid varint fields": {
			config: parser.BeelzebubServiceConfiguration{Framing: &parser.Framing{Mode: "varint-length-prefix"}},
			want:   "framing varint-length-prefix fields are invalid",
			level:  parser.LevelError,
		},
		"invalid length-prefix fields": {
			config: parser.BeelzebubServiceConfiguration{Framing: &parser.Framing{Mode: "length-prefix", LengthSize: 9}},
			want:   "framing length-prefix fields are invalid",
			level:  parser.LevelError,
		},
		"unknown framing mode": {
			config: parser.BeelzebubServiceConfiguration{Framing: &parser.Framing{Mode: "bogus"}},
			want:   `framing mode "bogus" is invalid`,
			level:  parser.LevelError,
		},
	}
	v := &TCPValidator{}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tc.config.Protocol = "tcp"
			issues := v.Validate(tc.config)
			assert.Contains(t, validationMessages(issues), tc.want)
			for _, issue := range issues {
				if issue.Message == tc.want {
					assert.Equal(t, tc.level, issue.Level)
				}
			}
		})
	}
}

func TestTCPValidator_ValidFramingModes(t *testing.T) {
	v := &TCPValidator{}
	for _, framing := range []*parser.Framing{
		{Mode: "ber"},
		{Mode: "length-prefix", LengthSize: 2},
	} {
		issues := v.Validate(parser.BeelzebubServiceConfiguration{
			Protocol:     "tcp",
			WireEncoding: "latin1",
			Framing:      framing,
			Commands:     []parser.Command{{Patches: []parser.Patch{{Type: "random", Length: 1}}}},
		})
		assert.Empty(t, issues, "framing %+v", framing)
	}
}
