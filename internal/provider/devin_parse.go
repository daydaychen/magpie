package provider

// Devin's session files name a call's model as a variant id (generation_model):
// these split one into the model and the effort, for the session reader.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
)

// DevinCredentialsPath is where Devin CLI keeps its credentials.
func DevinCredentialsPath() string {
	if runtime.GOOS == "windows" {
		if app := appdir.Getenv("APPDATA"); app != "" {
			return filepath.Join(app, "devin", "credentials.toml")
		}
	}
	base := appdir.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "devin", "credentials.toml")
}

// devinLevels are the effort words Devin's variant ids end in (swe-2-high,
// …_HIGH, gpt-6-sol-none), and the level each is.
var devinLevels = []struct{ word, level string }{
	{"none", "none"}, {"xhigh", "xhigh"}, {"minimal", "minimal"}, {"min", "minimal"},
	{"low", "low"}, {"medium", "medium"}, {"high", "high"}, {"max", "max"},
}

// devinTiers are the words a variant id may end in after its effort, for a
// quicker run of the same model at that effort: claude-opus-5-5-high-fast,
// gpt-6-sol-high-priority.
var devinTiers = []struct{ word, label string }{{"fast", "Fast"}, {"priority", "Priority"}}

// devinLevel is the effort a Devin id says it runs at, "" when it says
// none (glm-5-2-1m) or is in a tier (claude-opus-5-5-high-fast, whose
// effort devinTierOf finds).
func devinLevel(id string) string {
	id = strings.ToLower(id)
	for _, l := range devinLevels {
		if strings.HasSuffix(id, "-"+l.word) || strings.HasSuffix(id, "_"+l.word) {
			return l.level
		}
	}
	return ""
}

// devinTierOf is the tier a Devin id is in and the effort it runs at:
// claude-opus-5-5-high-fast is ("fast", "high"), swe-2-high ("", "high").
func devinTierOf(id string) (tier, level string) {
	low := strings.ToLower(id)
	for _, t := range devinTiers {
		for _, sep := range []string{"-", "_"} {
			if rest, ok := strings.CutSuffix(low, sep+t.word); ok {
				if l := devinLevel(rest); l != "" {
					return t.word, l
				}
			}
		}
	}
	return "", devinLevel(id)
}

// DevinModelEffort splits a Devin variant id into the model it runs and the
// effort it runs at: swe-2-high is ("swe-2", "high"),
// claude-opus-5-5-high-fast ("claude-opus-5-5-fast", "high"), and an id
// that names no effort (glm-5-2-1m, swe-1-6-fast) is itself with none.
func DevinModelEffort(id string) (model, effort string) {
	tier, level := devinTierOf(id)
	if level == "" {
		return id, ""
	}
	rest, sep := id, ""
	if tier != "" {
		rest, sep = id[:len(id)-len(tier)-1], id[len(id)-len(tier)-1:len(id)-len(tier)]
	}
	low := strings.ToLower(rest)
	for _, l := range devinLevels {
		if l.level != level {
			continue
		}
		for _, s := range []string{"-", "_"} {
			if strings.HasSuffix(low, s+l.word) {
				return rest[:len(rest)-len(l.word)-1] + sep + id[len(id)-len(tier):], level
			}
		}
	}
	return id, level
}
