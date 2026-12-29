package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

func fakeJWT(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "h." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

func writeFile(t *testing.T, path string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// signIn writes a Codex and a Copilot login into a temp home.
func signIn(t *testing.T) string {
	t.Helper()
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows: os.UserHomeDir reads this, not HOME
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	exp := float64(time.Now().Add(time.Hour).Unix())
	writeFile(t, filepath.Join(home, ".codex", "auth.json"), map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"id_token":      fakeJWT(map[string]any{"email": "me@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro", "chatgpt_account_id": "acct-1"}}),
			"access_token":  fakeJWT(map[string]any{"exp": exp}),
			"refresh_token": "r", "account_id": "acct-1",
		},
	})
	// Codex lists its models in its own cache; magpie reads that, nothing else.
	writeFile(t, filepath.Join(home, ".codex", "models_cache.json"), map[string]any{
		"models": []any{map[string]any{"slug": "gpt-5.5", "display_name": "GPT-5.5", "visibility": "list", "priority": 1}},
	})
	writeFile(t, filepath.Join(home, ".config", "github-copilot", "apps.json"), map[string]any{
		"github.com:Iv1.x": map[string]any{"user": "octocat", "oauth_token": "gho_x"},
	})
	return home
}

// isolate keeps tests off the machine's own Claude Code Keychain
// logins and forgets anything a previous test cached.
func isolate(t testing.TB) {
	t.Helper()
	// nor a read a test before it left running, though it isolated nothing
	endReadsOut(t, "before the test")
	oldKeychain, oldBase, oldExe := claudeKeychain, claudeBase, claudeExecutable
	oldDevin := DevinExecutable
	// a read this test leaves running ends with it (#3174): registered
	// first, this runs after every other cleanup, with the test's fakes
	// let go
	t.Cleanup(func() { endReadsOut(t, "after the test") })
	claudeKeychain = false
	claudeExecutable = func() string { return "" }
	// a Claude sign-in with no Claude Code downloads one: never in a test
	oldDownload := downloadClaudeCode
	downloadClaudeCode = func(context.Context) error { return errors.New("no Claude Code download in tests") }
	t.Cleanup(func() { downloadClaudeCode = oldDownload })
	// the machine's own devin, if it has one, is no test's
	DevinExecutable = func() string { return "" }
	// nor the login shell's Gemini key (agy's, import_agy.go)
	oldAgyEnv := agyLoginEnv
	agyLoginEnv = func(string) string { return "" }
	t.Cleanup(func() { agyLoginEnv = oldAgyEnv })
	// nor agy's keyring entry (#1908): a test switching agy's account
	// gets a stand-in of its own, never the system's
	oldAgyKeyring := agyKeyringHere
	agyKeyringHere = func() (agyKeyring, error) { return nil, errors.New("no system keyring in tests") }
	t.Cleanup(func() { agyKeyringHere = oldAgyKeyring })
	forgetClaudeCredential()
	forgetClaudeStatus()
	devinStatus.forget()
	// nor Codex's keychain item (#2367): a test's has nothing in it,
	// whatever the system
	oldCodexKeychain, oldCodexHere := codexKeychain, codexKeychainHere
	codexKeychain = &fakeKeychain{}
	resetCodexKeychain()
	// a test's keychain answers at once: however loaded the machine, a
	// read isn't taken for one waiting on a prompt
	oldHold := keychainHold
	keychainHold = time.Minute
	// nor an account's allowance another test read, which LoginUsage and
	// the Usage page share
	loginUsageCache.Lock()
	loginUsageCache.m, loginUsageCache.pending = nil, nil
	loginUsageCache.Unlock()
	// nor what Copilot refused an account, or its sessions and picks: they
	// are kept by GitHub token, and every test signed in (signIn) has the
	// same one
	ForgetCopilotForTest()
	// nor the plans' and keys' cards: PlanQuotas and KeyBalances keep them
	// a minute, and CachedCards hands them on whatever their age
	forgetPlanQuotas()
	ForgetBalances()
	// nor when another test asked a saved account's list
	codexSavedAsked.Lock()
	codexSavedAsked.m = map[string]time.Time{}
	codexSavedAsked.Unlock()
	// nor which Codex sign-in another test's ChatGPT API account was found
	// to be (siwcTwin)
	forgetSIWCTwins()
	t.Cleanup(func() {
		claudeKeychain, claudeBase, claudeExecutable = oldKeychain, oldBase, oldExe
		DevinExecutable = oldDevin
		codexKeychain, codexKeychainHere = oldCodexKeychain, oldCodexHere
		keychainHold = oldHold
		resetCodexKeychain()
		forgetClaudeCredential()
		forgetClaudeStatus()
		devinStatus.forget()
	})
}

func endReadsOut(t testing.TB, when string) {
	t.Helper()
	deadline := time.After(time.Minute) // a read gives up after 30s
	for {
		readsOut.Lock()
		n, idle := readsOut.n, readsOut.idle
		readsOut.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-idle:
		case <-deadline:
			t.Errorf("%d allowance or usage reads still ran a minute %s", n, when)
			return
		}
	}
}

// claudeSignIn writes a Claude Code OAuth login into a temp home.
func claudeSignIn(t *testing.T, home string, expiry time.Time) string {
	t.Helper()
	path := filepath.Join(home, ".claude", ".credentials.json")
	writeFile(t, path, map[string]any{
		"claudeAiOauth": map[string]any{
			"accessToken": "sk-ant-oat01-old", "refreshToken": "sk-ant-ort01-old",
			"expiresAt": expiry.UnixMilli(), "subscriptionType": "max",
			"scopes": []string{"user:inference", "user:profile"},
		},
		// what magpie must not clobber when it writes a refreshed token back
		"mcpOAuth": map[string]any{"plugin:slack:slack|x": map[string]any{"serverName": "Slack"}},
	})
	return path
}

// claudeHome sets up a temp home with the usual env; the caller adds credentials.
func claudeHome(t *testing.T) string {
	t.Helper()
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Windows finds the home in USERPROFILE
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	// a plugin host is this test's HOME's: one an earlier test left up
	// would answer a sign-out in that test's files, not these (#6761), so
	// none is up before, and the one this test starts ends with it
	stopPluginHost()
	t.Cleanup(stopPluginHost)
	forgetClaudeCredential()
	return home
}

// stopPluginHost stops a plugin host that is up, so the next call starts
// one under the HOME it is made in.
func stopPluginHost() {
	if plugin.Running() {
		plugin.Restart()
	}
}

// fakeKeychain is the system keychain for a test: no test reaches the
// user's own (isolate puts an empty one in).
type fakeKeychain struct {
	mu           sync.Mutex
	items        map[string][]byte // by account
	findErr      error             // every Find answers it
	statErr      error             // every Stat answers it
	putErr       error
	finds, puts  int
	stats        int
	removes      int
	findAccounts []string
	// gate, when set, holds every Find until it is closed: the user at
	// macOS' prompt
	gate chan struct{}
}

func (k *fakeKeychain) Find(service, account string) ([]byte, error) {
	k.mu.Lock()
	gate := k.gate
	k.finds++
	k.mu.Unlock()
	if gate != nil {
		<-gate
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.findAccounts = append(k.findAccounts, account)
	if service != codexKeychainService {
		return nil, errors.New("not Codex's service: " + service)
	}
	if k.findErr != nil {
		return nil, k.findErr
	}
	b, ok := k.items[account]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return append([]byte(nil), b...), nil
}

// Stat dates the item by what it holds: it moves when the item changes,
// as macOS' modification date does.
func (k *fakeKeychain) Stat(service, account string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.stats++
	if k.statErr != nil {
		return "", k.statErr
	}
	b, ok := k.items[account]
	if !ok || service != codexKeychainService {
		return "", fs.ErrNotExist
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8]), nil
}

func (k *fakeKeychain) set(account string, b []byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.items[account] = b
}

func (k *fakeKeychain) counts() (finds, stats int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.finds, k.stats
}

func (k *fakeKeychain) Put(service, account string, secret []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.puts++
	if k.putErr != nil {
		return k.putErr
	}
	if k.items == nil {
		k.items = map[string][]byte{}
	}
	k.items[account] = append([]byte(nil), secret...)
	return nil
}

func (k *fakeKeychain) Remove(service, account string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.removes++
	delete(k.items, account)
	return nil
}

func (k *fakeKeychain) item(account string) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.items[account]
}

// codexInKeychain moves signIn's auth.json into a fake keychain item, as
// Codex 0.162 does with cli_auth_credentials_store = store: the item on
// one line, with a field magpie doesn't know, and auth.json gone.
func codexInKeychain(t *testing.T, home, store string) (*fakeKeychain, string) {
	t.Helper()
	dir := filepath.Join(home, ".codex")
	b, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	m["agent_identity"] = map[string]any{"kept": "as is"}
	one, _ := json.Marshal(m)
	os.Remove(filepath.Join(dir, "auth.json"))
	os.WriteFile(filepath.Join(dir, "config.toml"), []byte("cli_auth_credentials_store = \""+store+"\"\n"), 0o600)
	k := &fakeKeychain{items: map[string][]byte{codexKeychainAccount(dir): one}}
	codexKeychain, codexKeychainHere = k, true // isolate puts them back
	resetCodexKeychain()
	return k, codexKeychainAccount(dir)
}

// Codex's account key is its compute_store_key: SHA-256 of the canonical
// CODEX_HOME, its first 16 hex digits after "cli|". A home reached
// through a link is the same item.

func FromPresetKey(t *testing.T, id, key string) Provider {
	p, err := FromPreset(id)
	if err != nil {
		t.Fatalf("no preset %s", id)
	}
	p.Key = key
	return p
}
