package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// maskOnceSetup is a vendor ("fake", Chat) with masking on for the word
// "acmecorp"; seen is what the vendor was sent; masked counts the masker's
// passes.
func maskOnceSetup(t *testing.T) (remote *httptest.Server, seen func() (string, http.Header), masked *atomic.Int32) {
	t.Helper()
	fresh(t)
	var mu sync.Mutex
	var body string
	var header http.Header
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		body, header = string(b), r.Header.Clone()
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"x","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{"acmecorp"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
	masked = scanCount(t)
	remote = httptest.NewServer(New().Handler())
	t.Cleanup(remote.Close)
	return remote, func() (string, http.Header) {
		mu.Lock()
		defer mu.Unlock()
		return body, header
	}, masked
}

// y0ngb1n on X: each gateway key says whether Settings › Privacy's masking
// applies to its requests. Off sends them as written, on masks them even
// where the settings mask nothing, and follow, like a request with no
// key, does what the settings say.
func TestKeyRedactSetting(t *testing.T) {
	_, seen, _ := maskOnceSetup(t) // masking on, the word "acmecorp"
	keys, secrets := newCaller(t, "Trusted", "External", "Plain")
	for i, mode := range []string{"off", "on", "follow"} {
		if _, err := access.Update("redact-key", access.Change{Key: keys[i].ID, Redact: mode}); err != nil {
			t.Fatal(err)
		}
	}
	gw := lanServer(t, New())
	send := func(secret, model string) string {
		t.Helper()
		body := `{"model":"` + model + `","messages":[{"role":"user","content":"a note about acmecorp"}]}`
		req, _ := http.NewRequest("POST", gw.URL+"/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%d %s", res.StatusCode, b)
		}
		got, _ := seen()
		return got
	}
	for i, c := range []struct {
		name   string
		masked bool
	}{{"off", false}, {"on", true}, {"follow", true}} {
		if got := send(secrets[i], "fake/m1"); strings.Contains(got, "acmecorp") == c.masked {
			t.Errorf("key %s: the vendor was sent %s", c.name, got)
		}
	}

	// the settings mask nothing: off and follow send as written, on masks
	// secrets and personal data by the defaults
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	const mail = "write to jo@quill.dev"
	for i, c := range []struct {
		name   string
		masked bool
	}{{"off", false}, {"on", true}, {"follow", false}} {
		body := `{"model":"fake/m1","messages":[{"role":"user","content":"` + mail + `"}]}`
		req, _ := http.NewRequest("POST", gw.URL+"/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secrets[i])
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		got, _ := seen()
		if strings.Contains(got, "jo@quill.dev") == c.masked {
			t.Errorf("settings off, key %s: the vendor was sent %s", c.name, got)
		}
	}
}

// A key's setting holds on every route that masks what goes to a vendor,
// not only chat: a web search's query is masked through maskedQuery, and
// a native call through maskTextHits.
func TestKeyRedactEveryRoute(t *testing.T) {
	fresh(t)
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{"acmecorp"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
	scanCount(t)
	for _, c := range []struct {
		mode   string
		masked bool
	}{{"", true}, {"on", true}, {"off", false}} {
		ctx := access.WithIdentity(context.Background(), access.Identity{KeyID: "k", Redact: c.mode})
		q, err := maskedQuery(ctx, "news about acmecorp", nil)
		if err != nil || strings.Contains(q, "acmecorp") != !c.masked {
			t.Errorf("search, key %q: %q %v", c.mode, q, err)
		}
		if _, got, _, err := maskTextHits(ctx, "news about acmecorp"); err != nil || strings.Contains(got, "acmecorp") != !c.masked {
			t.Errorf("text, key %q: %q %v", c.mode, got, err)
		}
	}
	// no key: the settings
	q, _ := maskedQuery(context.Background(), "news about acmecorp", nil)
	if strings.Contains(q, "acmecorp") {
		t.Errorf("a request with no key went unmasked: %q", q)
	}
}
