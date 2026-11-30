package plugins

import (
	"fmt"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
)

type LLMPluginValidator struct{}

func (v *LLMPluginValidator) Name() string {
	return LLMPluginName
}

func (v *LLMPluginValidator) Validate(config parser.BeelzebubServiceConfiguration) []parser.ValidationIssue {
	if !usesPlugin(config, LLMPluginName) {
		return nil
	}

	var issues []parser.ValidationIssue

	switch config.Plugin.LLMProvider {
	case "ollama", "openai":
	case "":
		issues = append(issues, parser.ValidationIssue{
			Level:   parser.LevelError,
			Message: "plugin LLMHoneypot requires llmProvider (valid: ollama, openai)",
		})
	default:
		issues = append(issues, parser.ValidationIssue{
			Level:   parser.LevelError,
			Message: fmt.Sprintf("invalid llmProvider %q, valid: ollama, openai", config.Plugin.LLMProvider),
		})
	}

	if config.Plugin.LLMModel == "" {
		issues = append(issues, parser.ValidationIssue{
			Level:   parser.LevelError,
			Message: "plugin LLMHoneypot requires llmModel",
		})
	}

	if config.Plugin.LLMProvider == "openai" && resolveOpenAIKey(config.Plugin.OpenAISecretKey, config.Plugin.Host) == "" {
		message := "openAISecretKey is empty for openai provider, set OPEN_AI_SECRET_KEY env var at runtime or openAISecretKey in config"
		if name, ok := parser.EnvRef(config.Plugin.OpenAISecretKey); ok {
			message = fmt.Sprintf("openAISecretKey references env var %s, which is unset", name)
		}
		issues = append(issues, parser.ValidationIssue{
			Level:   parser.LevelWarning,
			Message: message,
		})
	}

	if config.Plugin.LLMProvider == "openai" && sendsEnvKeyToCustomHost(config.Plugin.OpenAISecretKey, config.Plugin.Host) {
		message := fmt.Sprintf("OPEN_AI_SECRET_KEY overrides openAISecretKey and is sent to custom host %q; this is deprecated: reference that provider's key with openAISecretKey: \"${PROVIDER_API_KEY}\", or %q to keep sending the OpenAI key on purpose", config.Plugin.Host, openAIKeyEnvRef)
		if name, ok := parser.EnvRef(config.Plugin.OpenAISecretKey); ok {
			message = fmt.Sprintf("openAISecretKey references env var %s, which is unset, so OPEN_AI_SECRET_KEY is sent to custom host %q instead; set %s", name, config.Plugin.Host, name)
		}
		issues = append(issues, parser.ValidationIssue{
			Level:   parser.LevelWarning,
			Message: message,
		})
	}

	return issues
}

func usesPlugin(config parser.BeelzebubServiceConfiguration, pluginName string) bool {
	for _, cmd := range config.Commands {
		if cmd.Plugin == pluginName {
			return true
		}
	}
	if config.FallbackCommand.Plugin == pluginName {
		return true
	}
	return false
}

func init() {
	parser.RegisterServiceValidator(&LLMPluginValidator{})
}
