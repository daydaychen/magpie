package gui

import (
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// modelMaker is the logo of a model's maker, known by its id (a relay's
// vendor/ prefix taken off), else by its name (Bedrock's us.anthropic.
// ids); "" for a maker magpie doesn't know. A provider's editor groups its
// models by it (WJaunita45604 on X).
func modelMaker(id, name string) string {
	if m := modelIcon(id); m != "" || name == "" {
		return m
	}
	return modelIcon(name)
}

// byFamily pairs a model id prefix with the vendor logo it belongs to.
var byFamily = []struct{ prefix, icon string }{
	{"claude", "claude-color"},
	{"gpt", "openai"}, {"o1", "openai"}, {"o3", "openai"}, {"o4", "openai"}, {"codex", "openai"},
	{"gemini", "gemini-color"}, {"gemma", "gemini-color"},
	{"deepseek", "deepseek-color"},
	{"grok", "xai"},
	{"kimi", "kimi"}, {"moonshot", "kimi"},
	{"glm", "zhipu-color"},
	{"qwen", "qwen-color"}, {"qwq", "qwen-color"},
	{"mistral", "mistral-color"}, {"codestral", "mistral-color"}, {"devstral", "mistral-color"}, {"magistral", "mistral-color"},
	{"minimax", "minimax-color"},
	{"mimo", "mimocode"}, {"xiaomi", "mimocode"},
	{"step", "stepfun"},
}

// modelIcon names the bundled logo for a model id.
func modelIcon(modelID string) string {
	id := strings.ToLower(modelID)
	if _, rest, ok := strings.Cut(id, "/"); ok { // "vendor/model" on relays
		id = rest
	}
	for _, f := range byFamily {
		if strings.HasPrefix(id, f.prefix) {
			return f.icon
		}
	}
	return ""
}

var _ = provider.IconForCatalog
