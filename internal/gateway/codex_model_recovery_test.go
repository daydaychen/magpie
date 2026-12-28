package gateway

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// An embedded client on the backend route needs the catalog signal alone.
// Other Responses routes keep their existing client detection.
func TestCodexEmbeddedSocketCatalogMetadataOnly(t *testing.T) {
	for _, path := range []string{CodexPath + "/responses", "/v1/responses", "/responses"} {
		t.Run(path, func(t *testing.T) {
			fresh(t)
			reply := func(w http.ResponseWriter, r *http.Request, n int) {
				w.Header().Set("X-Models-Etag", `W/"upstream"`)
				w.Header().Set("X-Codex-Turn-State", "state")
				w.Header().Set("X-Codex-Primary-Used-Percent", "12")
				(&respUp{}).ServeHTTP(w, r)
			}
			chatgpt(t, func(w http.ResponseWriter, r *http.Request) { reply(w, r, 1) })
			sockUp(t, &respUp{reply: reply})
			p, err := provider.Find("fake")
			if err != nil {
				t.Fatal(err)
			}
			p.ReplyHeaders = []string{"X-Models-Etag", "X-Codex-Turn-State", "X-Codex-Primary-Used-Percent"}
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			_, ts := sockServer(t)
			h := http.Header{"Authorization": {"Bearer chatgpt-token"}, "Originator": {"orca_desktop"}, "User-Agent": {"orca_desktop/1.0"}}
			c, _, err := dialSock(t, ts, path, h)
			if err != nil {
				t.Fatal(err)
			}
			frame := create("", userHi)
			if path == CodexPath+"/responses" {
				frame = strings.ReplaceAll(frame, "fake/m1", "gpt-5.5")
			}
			frames := c.turn(frame)
			metadata := 0
			for _, f := range frames {
				switch f.Get("type").String() {
				case "response.metadata", "codex.rate_limits":
					t.Errorf("embedded client received an unrelated header frame: %s", f.Raw)
				case "codex.response.metadata":
					metadata++
				}
			}
			want := 0
			if path == CodexPath+"/responses" {
				want = 1
			}
			if metadata != want || last(frames).Get("type").String() != "response.completed" {
				t.Errorf("metadata count %d, want %d, frames %v", metadata, want, frames)
			}
		})
	}
}
