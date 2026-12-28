package gateway

import (
	"github.com/yetone/magpie/internal/testenv"
	"strconv"
	"runtime"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// from // from internal/gateway/handover_test.go
func (l *heldListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil && l.hold.Swap(false) {
		close(l.took)
		<-l.let
	}
	return c, err
}

// from internal/gateway/claude_account_handoff_test.go
func (turnWriter) Close() error { return nil }

// from internal/gateway/usage_cache_test.go
func (v cachingVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if v.wire == "" { // as the path asks: a plugin's models speak each their own
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages"):
			v.wire = "anthropic"
		case strings.Contains(r.URL.Path, "enerateContent"):
			v.wire = "gemini"
		case strings.HasSuffix(r.URL.Path, "/responses"):
			v.wire = "responses"
		default:
			v.wire = "chat"
		}
	}
	stream := strings.Contains(string(b), `"stream":true`) || strings.Contains(r.URL.Path, "streamGenerateContent")
	var whole string
	var events []string
	switch v.wire {
	case "anthropic":
		whole = `{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":12,"output_tokens":7,"cache_read_input_tokens":300,"cache_creation_input_tokens":40,"cache_creation":{"ephemeral_5m_input_tokens":40,"ephemeral_1h_input_tokens":0}}}`
		// Anthropic tells the cache in message_start; message_delta's
		// usage carries the output alone
		events = []string{
			"event: message_start\ndata: " + `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":12,"output_tokens":1,"cache_read_input_tokens":300,"cache_creation_input_tokens":40,"cache_creation":{"ephemeral_5m_input_tokens":40,"ephemeral_1h_input_tokens":0}}}}`,
			"event: content_block_start\ndata: " + `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			"event: content_block_delta\ndata: " + `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
			"event: content_block_stop\ndata: " + `{"type":"content_block_stop","index":0}`,
			"event: message_delta\ndata: " + `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
			"event: message_stop\ndata: " + `{"type":"message_stop"}`,
		}
	case "chat", "chat-anthropic-names", "chat-deepseek", "chat-zero-details", "chat-moonshot", "chat-mistral", "chat-mistral-zero-details":
		u := map[string]string{
			// OpenAI's: prompt_tokens counts the cached ones too
			"chat": `{"prompt_tokens":352,"completion_tokens":7,"total_tokens":359,"prompt_tokens_details":{"cached_tokens":300}}`,
			// a relay in front of Claude, in Anthropic's own words
			"chat-anthropic-names": `{"prompt_tokens":12,"completion_tokens":7,"total_tokens":19,"cache_read_input_tokens":300,"cache_creation_input_tokens":40}`,
			// DeepSeek's hits and misses
			"chat-deepseek": `{"prompt_tokens":352,"completion_tokens":7,"total_tokens":359,"prompt_cache_hit_tokens":300,"prompt_cache_miss_tokens":52}`,
			// a relay that puts DeepSeek's hits beside a 0 of OpenAI's
			"chat-zero-details": `{"prompt_tokens":352,"completion_tokens":7,"total_tokens":359,"prompt_tokens_details":{"cached_tokens":0},"prompt_cache_hit_tokens":300,"prompt_cache_miss_tokens":52}`,
			// Moonshot's top-level cached_tokens beside a 0 of OpenAI's
			"chat-moonshot": `{"prompt_tokens":352,"completion_tokens":7,"total_tokens":359,"prompt_tokens_details":{"cached_tokens":0},"cached_tokens":300}`,
			// Mistral's older top-level num_cached_tokens, alone and beside
			// a 0 of OpenAI's, counted in prompt_tokens (daoche_wuzui on X)
			"chat-mistral":              `{"prompt_tokens":352,"completion_tokens":7,"total_tokens":359,"num_cached_tokens":300}`,
			"chat-mistral-zero-details": `{"prompt_tokens":352,"completion_tokens":7,"total_tokens":359,"prompt_tokens_details":{"cached_tokens":0},"num_cached_tokens":300}`,
		}[v.wire]
		whole = `{"id":"c1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":` + u + `}`
		events = []string{
			`data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"hi"}}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[],"usage":` + u + `}`,
			`data: [DONE]`,
		}
	case "responses":
		u := `{"input_tokens":352,"output_tokens":7,"total_tokens":359,"input_tokens_details":{"cached_tokens":300},"output_tokens_details":{"reasoning_tokens":0}}`
		resp := `{"id":"r1","object":"response","status":"completed","model":"m1","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"hi","annotations":[]}]}],"usage":` + u + `}`
		whole = resp
		events = []string{
			"event: response.created\ndata: " + `{"type":"response.created","response":{"id":"r1","object":"response","status":"in_progress","model":"m1","output":[]}}`,
			"event: response.output_item.added\ndata: " + `{"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","status":"in_progress","content":[]}}`,
			"event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"hi"}`,
			"event: response.output_item.done\ndata: " + `{"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"hi","annotations":[]}]}}`,
			"event: response.completed\ndata: " + `{"type":"response.completed","response":` + resp + `}`,
		}
	case "gemini":
		u := `{"promptTokenCount":352,"candidatesTokenCount":7,"totalTokenCount":359,"cachedContentTokenCount":300}`
		whole = `{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP","index":0}],"usageMetadata":` + u + `,"modelVersion":"m1","responseId":"g1"}`
		events = []string{
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"index":0}],"modelVersion":"m1","responseId":"g1"}`,
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":""}]},"finishReason":"STOP","index":0}],"usageMetadata":` + u + `,"modelVersion":"m1","responseId":"g1"}`,
		}
	}
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, whole)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, ev := range events {
		io.WriteString(w, ev+"\n\n")
	}
}

// from internal/gateway/claude_account_handoff_test.go
func (w turnWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { go w.turn() })
	return len(p), nil
}

// from internal/gateway/usage_cache_rounds_test.go
// anthCacheStart reports the writes billed for one Anthropic round.
func anthCacheStart(writes int, split bool) string {
	usage := fmt.Sprintf(`"cache_creation_input_tokens":%d`, writes)
	if split {
		usage += fmt.Sprintf(`,"cache_creation":{"ephemeral_5m_input_tokens":%d,"ephemeral_1h_input_tokens":0}`, writes)
	}
	return `{"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"m","content":[],"usage":{` + usage + `}}}`
}

// from internal/gateway/automode_test.go
// askClassifier sends Claude Code's classifier ask to s, as Claude Code does:
// waiting for the whole reply.
func askClassifier(t *testing.T, s *Server, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}

// from internal/gateway/claude_rewritten_test.go
func assistant(s string) string { return fmt.Sprintf(`{"role":"assistant","content":%q}`, s) }

// from internal/gateway/automode_test.go
// autoModeAsk is Claude Code's auto mode classifier's first stage as it
// sends it: its prompt asking for <block>yes</block> or <block>no</block>,
// the conversation so far as a user message, the transcript in one of its
// own, no tools, thinking off and 64 tokens to answer in (#250).
func autoModeAsk(model string) string {
	return `{"model":"` + model + `","max_tokens":64,"temperature":1,"stream":true,
	  "system":[{"type":"text","text":"You are a security monitor for an autonomous coding agent.\n## Output Format\nAnswer <block>yes</block><category>…</category><reason>…</reason> to block the action, else <block>no</block>."}],
	  "thinking":{"type":"disabled"},
	  "stop_sequences":["</block>"],
	  "messages":[
	    {"role":"user","content":[{"type":"text","text":"The user's settings allow reading and editing files in the project."}]},
	    {"role":"user","content":[{"type":"text","text":"<transcript>\n"},{"type":"text","text":"User: tidy up the build\nAction: Bash rm -rf build/\n"},{"type":"text","text":"</transcript>\n"}]}]}`
}

// from internal/gateway/usage_cache_test.go
// cachingVendor answers in one wire format, whole or streamed, with a
// usage that says what it read from its prompt cache and what it wrote to
// it, each in that format's own words (#1839).
type cachingVendor struct{ wire string }

// from internal/gateway/claude_subagent_test.go
// claudeSubagentBody is the request a subagent of kind sent, asking for
// model.
func claudeSubagentBody(t *testing.T, kind, model string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "claude_subagents", kind+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	v["model"] = model
	v["stream"] = false
	out, _ := json.Marshal(v)
	return out
}

// from internal/gateway/claude_persist_test.go
// compacted is Claude Code's /compact of a conversation whose last reply
// called read (toolu_1): the call's result, and the summary asked after it.
const compacted = `[{"role":"user","content":"a1"},` +
	`{"role":"assistant","content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"toolu_1","name":"read","input":{}}]},` +
	`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"the file read"},{"type":"text","text":"Your task is to create a detailed summary of the conversation so far."}]}]`

// from internal/gateway/handover_test.go
// heldListener holds the next connection it takes, once told to, until
// let go: as a busy machine can hold the goroutine that took one, before
// net/http notes it.
type heldListener struct {
	net.Listener
	hold atomic.Bool
	took chan struct{} // closed once it holds one
	let  chan struct{} // closed to hand it on
}

// from internal/gateway/image_input_test.go
func imageInputBool(v bool) *bool { return &v }

// from internal/gateway/claude_refusal_fallback_test.go
func joined(parts ...[]string) []string {
	var all []string
	for _, p := range parts {
		all = append(all, p...)
	}
	return all
}

// from internal/gateway/cap_near_test.go
func jsonFloat(n float64) string {
	bs, _ := json.Marshal(n)
	return string(bs)
}

// from internal/gateway/reasoning_state_anthropic_test.go
// jsonIs says whether a value is the JSON want is, compacted.
func jsonIs(t *testing.T, got any, want string) bool {
	t.Helper()
	g, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	if err := json.Compact(&w, []byte(want)); err != nil {
		t.Fatal(err)
	}
	// both through one decode, so key order is the same
	var gv, wv any
	json.Unmarshal(g, &gv)
	json.Unmarshal(w.Bytes(), &wv)
	a, _ := json.Marshal(gv)
	b, _ := json.Marshal(wv)
	return bytes.Equal(a, b)
}

// from internal/gateway/key_slots_test.go
// keyCap gives the key id a MaxConcurrency of n.
func keyCap(t *testing.T, id string, n int) {
	t.Helper()
	if _, err := access.Update("concurrency-key", access.Change{Key: id, MaxConcurrency: n}); err != nil {
		t.Fatal(err)
	}
}

// from internal/gateway/key_slots_test.go
// lanServer serves s as it is to another computer on the LAN.
func lanServer(t *testing.T, s *Server) *httptest.Server {
	h := lanGuard(s.Handler())
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.168.1.9:5000"
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(gw.Close)
	return gw
}

// from internal/gateway/handover_test.go
// serveOn starts s's ListenAndServe and waits for it to listen.
func listening(t *testing.T, s *Server) (stop context.CancelFunc, done <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan error, 1)
	go func() { ch <- s.ListenAndServe(ctx) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s.lnMu.Lock()
		ln := s.ln
		s.lnMu.Unlock()
		if ln != nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("the gateway never listened")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cancel, ch
}

// from internal/gateway/cap_near_test.go
// nearCapBackend is a ChatGPT backend for the near-cap tests: each
// account's five hours read at used[acct] by /wham/usage, every turn held
// until open is closed. A turn's reply says the account is at heard[acct]
// (its codex.rate_limits event), or nothing of it when heard has none; once
// a turn has ended, /wham/usage says after[acct] when it has one.
type nearCapBackend struct {
	mu          sync.Mutex
	used, after map[string]float64
	heard       map[string]float64
	tried       []string
	ended       int
	open        chan struct{}
	five, week  int64
}

// from internal/gateway/cap_near_test.go
type nearReply struct {
	code int
	body string
}

// from internal/gateway/claude_callback_addr_test.go
// ownIPv4 is an IPv4 address of one of this computer's interfaces that
// isn't loopback, "" when it has none.
func ownIPv4() string {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
				return n.IP.String()
			}
		}
	}
	return ""
}

// from internal/gateway/claude_tool_result_text_test.go
func parsed(t *testing.T, body string) *Request {
	t.Helper()
	req, err := parse(provider.Anthropic, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// from internal/gateway/cap_near_test.go
// readNearCapUsage waits for the reading to finish rather than giving a busy
// full-suite run five seconds to finish it. The backend read and its waiting
// callers are bounded by their own states, and the test runner still bounds a
// genuinely stuck test.
func readNearCapUsage(t *testing.T, users ...string) {
	t.Helper()
	if !readUsageNow(t.Context(), "codex", users...) {
		t.Fatal("never read")
	}
}

// from internal/gateway/reasoning_state_anthropic_test.go
// redactedBlock is a redacted_thinking block as Anthropic's extended
// thinking docs give it.
const redactedBlock = `{"type":"redacted_thinking","data":"EmwKAhgBEgy3va3pzix/LafPsn4aDFIT2Xlxh0L5L8rLVyIwxtE3rAFBa8cr3qpPkNRj2YfWXGmKDxH4mPnZ5sQ7vB5URj2pabUKZOJV4Dw=="}`

// from internal/gateway/readonly_test.go
// requestsFor is a request a pattern is routed, one per method it takes.
func requestsFor(pattern string) [][2]string {
	methods, path := []string{"GET", "POST", "PUT", "DELETE"}, pattern
	if m, p, ok := strings.Cut(pattern, " "); ok {
		methods, path = []string{m}, p
	}
	switch {
	case path == "/":
		path = "/no/such/route" // the catch-all
	case strings.HasSuffix(path, "{$}"):
		path = strings.TrimSuffix(path, "{$}") // that path alone
	case strings.HasSuffix(path, "/"):
		path += "x" // a subtree: a path under it
	}
	path = wildcard.ReplaceAllString(path, "x")
	var out [][2]string
	for _, m := range methods {
		out = append(out, [2]string{m, path})
	}
	return out
}

// from internal/gateway/automode_test.go
// reviewIn is the safeguard_results of a streamed reply's message_delta,
// where Claude Code reads them.
func reviewIn(t *testing.T, stream string) string {
	t.Helper()
	for _, e := range events(stream) {
		if e["type"] == "message_delta" {
			if d, _ := e["delta"].(map[string]any); d["safeguard_results"] != nil {
				b, _ := json.Marshal(d["safeguard_results"])
				return string(b)
			}
		}
	}
	return ""
}

// from internal/gateway/claude_ended_run_test.go
// safeguards is what Claude Code in auto mode sends with each turn; a
// run is told it with a control request before the turn (setSafeguards).
const safeguards = `"safeguards":[{"type":"dangerous_tool_use","classifier_context":"The user allows file edits in the project."}],`

// from internal/gateway/automode_test.go
// saidNo reports whether a reply's text is the classifier's "no", however
// its JSON escapes the tag.
func saidNo(body string) bool {
	return strings.Contains(body, "<block>no") || strings.Contains(body, "u003cblock") && strings.Contains(body, "u003eno")
}

// from internal/gateway/automode_test.go
// sameReview reports whether a and b are the same JSON value.
func sameReview(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// from internal/gateway/claude_tui_call_test.go
// se is a stream_event line, as the helper tells what its tap read.
func se(event string) string { return `{"type":"stream_event","event":` + event + `}` }

// from internal/gateway/cap_near_test.go
func (b *nearCapBackend) sent() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.tried...)
}

// from internal/gateway/reasoning_state_anthropic_test.go
// translateStream runs an upstream's stream (its data lines) through the
// decoder of to and the encoder of from, as forwardTranslated's reply is.
func translateStream(t *testing.T, to, from provider.Protocol, lines ...string) []map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	enc := makeEncoder(from, newSSEWriter(rec), &Request{Model: "m", Stream: true})
	dec := decoder(to)
	for _, l := range lines {
		if err := dec(l, enc.event); err != nil {
			t.Fatal(err)
		}
	}
	enc.finish()
	return sseData(t, rec.Body.Bytes())
}

// from internal/gateway/reasoning_state_anthropic_test.go
// translateWhole runs an upstream's stream through the decoder of to and
// the collector, rendered for a from client that didn't stream.
func translateWhole(t *testing.T, to, from provider.Protocol, lines ...string) map[string]any {
	t.Helper()
	var c collector
	dec := decoder(to)
	for _, l := range lines {
		if err := dec(l, c.add); err != nil {
			t.Fatal(err)
		}
	}
	var out map[string]any
	b := render(from, c.finish(), &Request{Model: "m"})
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return out
}

// from internal/gateway/claude_account_handoff_test.go
// turnWriter is a run's stdin that has its agent answer the next turn it
// is told.
type turnWriter struct {
	once *sync.Once
	turn func()
}

// from internal/gateway/claude_rewritten_test.go
func user(s string) string      { return fmt.Sprintf(`{"role":"user","content":%q}`, s) }

// from internal/gateway/cap_near_test.go
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}

// from internal/gateway/usage_last_prompt_test.go
func wantPrompt(t *testing.T, got map[string]float64, input, write, read float64) {
	t.Helper()
	if got["input_tokens"] != input || got["cache_creation_input_tokens"] != write || got["cache_read_input_tokens"] != read {
		t.Errorf("client told input %v, cache writes %v, cache reads %v; want the last request's %v, %v, %v",
			got["input_tokens"], got["cache_creation_input_tokens"], got["cache_read_input_tokens"], input, write, read)
	}
}

// from internal/gateway/readonly_test.go
var wildcard = regexp.MustCompile(`\{[a-z]+(\.\.\.)?\}`)

// from internal/gateway/claude_made_first_test.go
// claudeMadeFirst signs Claude Code in to a@example.com, with
// b@example.com added in magpie beside it, as nil_1024 had them, and puts
// a Claude Code in PATH that answers as the account whose sign-in it reads
// at each turn, from the config directory it runs in, as Claude Code reads
// its keychain again every half minute: b's 5 hours are spent, a's not;
// with bRefuses b's turns are turned away as Claude Code does, out of
// quota, else answered.
func claudeMadeFirst(t *testing.T, bRefuses bool) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	noRests() // a rest an earlier test left must not hold this account (#6717)
	t.Cleanup(noRests)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	oauth := func(tok string) map[string]any {
		return map[string]any{"claudeAiOauth": map[string]any{"accessToken": tok, "refreshToken": tok + "-refresh",
			"expiresAt": time.Now().Add(8 * time.Hour).UnixMilli(), "subscriptionType": "max"}}
	}
	os.MkdirAll(filepath.Join(home, ".claude"), 0o700)
	os.WriteFile(filepath.Join(home, ".claude", ".credentials.json"), mustJSON(oauth("tok-a")), 0o600)
	os.WriteFile(filepath.Join(home, ".claude.json"), mustJSON(map[string]any{
		"oauthAccount": map[string]any{"emailAddress": "a@example.com", "accountUuid": "u-a"}}), 0o600)
	os.MkdirAll(filepath.Dir(provider.Path()), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), mustJSON([]map[string]any{
		{"agent": "claude", "user": "b@example.com", "plan": "max", "on": true, "seen": time.Now(), "auth": oauth("tok-b"),
			"profile": map[string]any{"emailAddress": "b@example.com", "accountUuid": "u-b"}},
	}), 0o600)

	bin := t.TempDir()
	refuses := ""
	if bRefuses {
		refuses = "yes"
	}
	session := time.Now().UTC().Add(3 * time.Hour).Format("Jan 2 at 3:04pm")
	reset := strconv.FormatInt(time.Now().Add(3*time.Hour).Unix(), 10)
	script := `#!/bin/sh
case "$1" in auth) exit 1;; esac
creds="${CLAUDE_CONFIG_DIR:-$HOME/.claude}/.credentials.json"
if [ "$2" = "/usage" ]; then
  used=10
  grep -q tok-b "$creds" && used=100
  echo '{"type":"result","is_error":false,"result":"Current session: '$used'% used · resets ` + session + ` (UTC)"}'
  exit 0
fi
n=0
while read -r line; do
  n=$((n+1))
  tok=$(grep -o 'tok-[a-z]*' "$creds" | head -1)
  if [ "$tok" = "tok-b" ]; then
    echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","rateLimitType":"five_hour","utilization":1,"resetsAt":` + reset + `}}'
    if [ -n "` + refuses + `" ]; then
      echo '{"type":"assistant","message":{"id":"x","model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"You'"'"'ve hit your limit"}]},"error":"rate_limit"}'
      echo '{"type":"result","subtype":"success","is_error":true,"result":"You'"'"'ve hit your limit"}'
      continue
    fi
  else
    echo '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","utilization":0.1,"resetsAt":` + reset + `}}'
  fi
  echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"'$tok' turn '$n'"}}}'
  echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
  echo '{"type":"stream_event","event":{"type":"message_stop"}}'
  echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
done
`
	testenv.Program(t, filepath.Join(bin, "claude"), script)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
}

// from internal/gateway/codex_developer_cache_test.go
// codexItem is a Responses input message, as Codex sends one.
func codexItem(role, text string) string {
	kind := "input_text"
	if role == "assistant" {
		kind = "output_text"
	}
	return `{"type":"message","role":"` + role + `","content":[{"type":"` + kind + `","text":` + strconv.Quote(text) + `}]}`
}

// from internal/gateway/cap_near_test.go
// nearCapAccounts, Codex's accounts signed in (me@example.com, and the
// spares) and the fake backend up, routes them in order, caps me at capAt
// and reads every one from the backend, waiting for me's reading to be
// want.
func nearCapAccounts(t *testing.T, capAt int, want float64, spares ...string) {
	t.Helper()
	old := allowances
	allowances = provider.Allowances
	t.Cleanup(func() { allowances = old })
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountCap("codex", "me@example.com", capAt); err != nil {
		t.Fatal(err)
	}
	users := append([]string{"me@example.com"}, spares...)
	// a reading begun now, not one an earlier test left that already
	// says want: the reading out would land after this test's reply was
	// heard and put its account back under its cap
	readNearCapUsage(t, users...)
	t.Cleanup(func() {
		for _, u := range users {
			provider.StaleAllowance("codex", u)
		}
	})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		n, _ := provider.Allowances("codex")["me@example.com"].For("gpt-5.5", time.Now())
		if n == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never read: %v%%", n)
		}
	}
}

// from internal/gateway/claude_resume_test.go
// resumeHarness runs Claude subscription requests through a script
// standing in for Claude Code, which keeps its session as Claude Code
// does: a file under its config folder's project for the folder it works
// in, the one --resume names when it is given one. Each run's arguments and
// the messages it was told go to its own log.
type resumeHarness struct {
	t      *testing.T
	s      *Server
	p      provider.Provider
	logs   string
	config string
	extra  string  // fields each request has besides its own, each with a comma after it
	from   string  // the requests' address, "" for httptest's (another computer's)
	who    *caller // who the requests are recorded as, as withCaller notes it; nil for none
	ua     string  // the requests' User-Agent, "" for none
}

// from internal/gateway/claude_side_question_test.go
// syncLog is the gateway's log, kept for a test to read.
type syncLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

