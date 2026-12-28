package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// What the official ACP adapter, @agentclientprotocol/codex-acp 2.12.1,
// makes Codex send: it initializes `codex app-server` with its package
// name as clientInfo.name (dist/index.js defaultClientInfo), which Codex
// takes for its originator and the head and tail of its User-Agent
// (codex-rs default_client.rs get_codex_user_agent). GokoShiki on Discord.
const codexACPUA = "@agentclientprotocol/codex-acp/0.172.0 (Mac OS 26.2.0; arm64) unknown (@agentclientprotocol/codex-acp; 2.12.1)"

const codexACPOriginator = "@agentclientprotocol/codex-acp"

// codexACPTurn is the headers a turn of Codex under the official adapter
// comes to magpie with.
func codexACPTurn() http.Header {
	return http.Header{
		"User-Agent":            {codexACPUA},
		"Originator":            {codexACPOriginator},
		"Version":               {"0.172.0"},
		"Session_id":            {"ses-acp"},
		"X-Client-Request-Id":   {"ses-acp"},
		"X-Codex-Window-Id":     {"ses-acp:0"},
		"X-Codex-Turn-Metadata": {`{"session_id":"ses-acp","turn_id":"t1"}`},
		"X-Openai-Subagent":     {"review"},
		"Authorization":         {"Bearer " + Token},
	}
}

func TestCodexACPIsCodex(t *testing.T) {
	for _, h := range []http.Header{
		{"User-Agent": {codexACPUA}},
		{"Originator": {codexACPOriginator}},
	} {
		if !fromCodex(h) {
			t.Errorf("fromCodex(%v) = false", h)
		}
	}
	agent := func(h http.Header) string {
		req := httptest.NewRequest("POST", "/v1/responses", nil)
		for k, v := range h {
			req.Header[k] = v
		}
		return agentOf(req)
	}
	if got := agent(codexACPTurn()); got != "codex" {
		t.Errorf("agentOf = %q, want codex", got)
	}
	// another magpie passing the adapter's originator on is still asked
	// as magpie, as it was for Codex CLI's
	if got := agent(http.Header{"User-Agent": {magpieUA()}, "Originator": {codexACPOriginator}}); got != "magpie" {
		t.Errorf("another magpie's: agentOf = %q, want magpie", got)
	}
	// another package of the same scope is not Codex
	other := http.Header{"User-Agent": {"@agentclientprotocol/other-acp/1.0.0"}}
	if fromCodex(other) {
		t.Errorf("fromCodex(%v) = true", other)
	}
}

// A key+URL relay that serves only Codex gets the adapter's turn as Codex
// sent it, as it does Codex CLI's (TestCodexHeadersReachKeyedRelay).
func TestCodexACPHeadersReachKeyedRelay(t *testing.T) {
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"r","object":"response","status":"completed","output":[]}`}
	setup(t, provider.Responses, f)
	in := codexACPTurn()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","input":"hi","stream":false}`))
	for k, v := range in {
		req.Header[k] = v
	}
	New().Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || f.calls == 0 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, k := range []string{"User-Agent", "Originator", "Version", "X-Codex-Window-Id", "X-Codex-Turn-Metadata"} {
		if got := f.head.Get(k); got != in.Get(k) {
			t.Errorf("%s: got %q, want %q", k, got, in.Get(k))
		}
	}
}
