package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// listAsk asks srv's list, naming tag in If-None-Match when set.
func listAsk(t *testing.T, url, tag string) (int, string, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url+"/v1/models", nil)
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("ETag"), string(b)
}

// A client polling the list with If-None-Match is answered 304 with no
// body, at once, while the list is the one it names, and the new list
// with its new tag once it changed. A tag it doesn't name, or none, is
// answered the list.
func TestModelsListConditional(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	srv := httptest.NewServer(New().Handler())
	defer srv.Close()

	_, tag, plain := listAsk(t, srv.URL, "")
	if tag == "" || !strings.HasPrefix(tag, `"`) {
		t.Fatalf("ETag %q", tag)
	}
	if _, again, body := listAsk(t, srv.URL, ""); again != tag || body != plain {
		t.Fatalf("the same list asked again: ETag %q (was %q), same body %v", again, tag, body == plain)
	}
	for _, named := range []string{tag, "W/" + tag, `"other", ` + tag, "*"} {
		code, again, body := listAsk(t, srv.URL, named)
		if code != http.StatusNotModified || again != tag || body != "" {
			t.Errorf("If-None-Match %s: %d, ETag %q, body %q; want 304 %s and none", named, code, again, body, tag)
		}
	}
	if code, _, body := listAsk(t, srv.URL, `"ml-other"`); code != 200 || body != plain {
		t.Errorf("another tag: %d, same body %v", code, body == plain)
	}

	if err := provider.Save(provider.Provider{ID: "fake2", Name: "Fake 2", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m2"}}); err != nil {
		t.Fatal(err)
	}
	code, now, body := listAsk(t, srv.URL, tag)
	if code != 200 || now == "" || now == tag || !strings.Contains(body, "m2") {
		t.Fatalf("after a change: %d, ETag %q (was %q), m2 listed %v", code, now, tag, strings.Contains(body, "m2"))
	}

	// a list refused is answered as before, untagged
	req, _ := http.NewRequest("GET", srv.URL+"/v1/models?kind=bogus", nil)
	req.Header.Set("If-None-Match", "*")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 400 || res.Header.Get("ETag") != "" {
		t.Errorf("a refused list: %d, ETag %q; want 400 and none", res.StatusCode, res.Header.Get("ETag"))
	}
}
