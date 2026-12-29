package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// saveLogins writes logins.json as ls.
func saveLogins(t *testing.T, ls ...savedLogin) {
	t.Helper()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	if err := writeLogins(ls); err != nil {
		t.Fatal(err)
	}
}

// loginOf is user's entry for agent in ls.
func loginOf(t *testing.T, ls []savedLogin, agent, user string) savedLogin {
	t.Helper()
	for _, l := range ls {
		if l.Agent == agent && l.User == user {
			return l
		}
	}
	t.Fatalf("no %s login for %q in %+v", agent, user, ls)
	return savedLogin{}
}

// shellFakes skips a test whose fake CLI is a shell script, which Windows
// can't run.
func shellFakes(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake CLI is a shell script")
	}
}

func mustPlugin(t *testing.T) plugin.Provider {
	t.Helper()
	for _, p := range plugin.Cached() {
		if p.ID == "fakeco" {
			return p
		}
	}
	t.Fatal("no fakeco plugin provider")
	return plugin.Provider{}
}

// movedPlugin sets up a retired built-in's plugin with id's accounts as
// auths (by key), the plugin's provider as though it had just been asked,
// with no Bun.
func movedPlugin(t *testing.T, id string, auths map[string]map[string]any) {
	t.Helper()
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	spec := "opencode-" + id + "-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", auths)
	plugin.UseCached([]plugin.Provider{{ID: id, Spec: spec, Name: strings.ToUpper(id[:1]) + id[1:],
		Methods: []plugin.Method{{Type: "oauth", Label: "Sign in"}}}})
	t.Cleanup(func() { plugin.UseCached(nil); plugin.Told() })
	old := pluginOwnUser
	t.Cleanup(func() { pluginOwnUser = old })
}

func listed(agent string) string {
	var out []string
	for _, l := range Logins(agent) {
		u := l.User
		if l.Active {
			u = "*" + u
		}
		if l.Own {
			u += " (own)"
		}
		out = append(out, u)
	}
	return strings.Join(out, ",")
}
