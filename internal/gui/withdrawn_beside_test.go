package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// The withdrawn Antigravity plugin is named while on; turned off, no line.
func TestWithdrawnBesideAgyCLI(t *testing.T) {
	cfg := pluginsSandbox(t)
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	list := func(off bool) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"plugins": []map[string]any{
			{"spec": "@magpie-community/opencode-antigravity-auth@latest", "off": off},
			{"spec": "@magpie-community/opencode-agy-cli-auth@latest"},
		}})
		if err := os.WriteFile(filepath.Join(cfg, "plugins.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	auths := func(m map[string]any) {
		t.Helper()
		b, _ := json.Marshal(m)
		if err := os.MkdirAll(filepath.Dir(plugin.AuthPath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plugin.AuthPath(), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := map[string]any{"type": "oauth", "refresh": "1//a|proj-a", "accountId": "a@x.com"}

	list(false)
	auths(map[string]any{"antigravity": old})
	got := withdrawnLines()
	if len(got) != 1 || got[0].Spec != "@magpie-community/opencode-antigravity-auth@latest" {
		t.Fatalf("on: %+v, want the line with its spec", got)
	}

	list(true)
	if got = withdrawnLines(); len(got) != 0 {
		t.Fatalf("turned off: %+v, want no line", got)
	}
}
