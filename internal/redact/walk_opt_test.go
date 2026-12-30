package redact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestUnderAndMayReach(t *testing.T) {
	roots := []string{"input.0.tools", "tools"}
	for _, tc := range []struct {
		path      string
		wantUnder bool
		wantReach bool
	}{
		{"", false, true},
		{"input", false, true},
		{"input.0", false, true},
		{"input.0.tools", true, true},
		{"input.0.tools.0.description", true, true},
		{"input.0.tools_extra", false, false},
		{"input.1", false, false},
		{"messages", false, false},
		{"messages.0.content", false, false},
		{"tools", true, true},
		{"tools.0.name", true, true},
		{"tools_cache", false, false},
	} {
		if got := under(tc.path, roots); got != tc.wantUnder {
			t.Errorf("under(%q) = %v, want %v", tc.path, got, tc.wantUnder)
		}
		if got := mayReach(tc.path, roots); got != tc.wantReach {
			t.Errorf("mayReach(%q) = %v, want %v", tc.path, got, tc.wantReach)
		}
	}
}

func TestWalkOnlyAndWalkNoPath(t *testing.T) {
	doc := []byte(`{
		"type": "response.function_call_arguments.delta",
		"messages": [
			{"role": "user", "content": "hello \"world\"", "extra": [1, true, null, {"nested": "skip"}]},
			{"role": "assistant", "thinking": {"type": "thinking", "signature": "sig1", "text": "secret 13800138000"}}
		],
		"tools": [{"name": "bash", "description": "run 13800138000"}]
	}`)

	var visited []string
	out, ok := walkOnly(doc, []string{"tools", "messages.1.thinking"}, func(path, key, s string) string {
		visited = append(visited, path)
		if key == "description" {
			return "run PHONE"
		}
		return s
	})
	if !ok {
		t.Fatal("walkOnly returned !ok on valid JSON")
	}
	for _, p := range visited {
		if strings.HasPrefix(p, "messages.0") || p == "type" {
			t.Fatalf("walkOnly visited pruned path %q", p)
		}
	}
	if !bytes.Contains(out, []byte(`"run PHONE"`)) {
		t.Fatalf("walkOnly did not rewrite target path: %s", out)
	}

	// walkNoPath visits every string without building path.
	var keys []string
	out2, ok := walkNoPath(doc, func(key, s string) string {
		keys = append(keys, key)
		return s
	})
	if !ok || !bytes.Equal(out2, doc) {
		t.Fatalf("walkNoPath no-op failed: ok=%v", ok)
	}
	if len(keys) == 0 {
		t.Fatal("walkNoPath visited no strings")
	}

	// Invalid JSON must still be rejected even inside skipped subtrees.
	for _, bad := range [][]byte{
		[]byte(`{"tools":{},"messages":[{"x":1,}]}`),
		[]byte(`{"tools":{},"messages":[{"x":"unterminated}]}`),
		[]byte(`{"tools":{},"messages":[1, 2,]}`),
		[]byte(`{"tools":{},"messages":{"bad": } }`),
	} {
		if _, ok := walkOnly(bad, []string{"tools"}, func(_, _, s string) string { return s }); ok {
			t.Errorf("walkOnly accepted invalid JSON: %s", bad)
		}
	}
}

func benchmarkPayload() []byte {
	var msgs []map[string]any
	for i := 0; i < 60; i++ {
		msgs = append(msgs, map[string]any{
			"role":    "user",
			"content": fmt.Sprintf("Turn %d: please inspect server 10.20.30.%d and contact user%d@example.com or 13800138%03d.", i, i%250, i, i),
		})
		msgs = append(msgs, map[string]any{
			"role": "assistant",
			"content": []map[string]any{
				{"type": "thinking", "signature": "sig-abc-123", "thinking": "Checking details for user@example.com."},
				{"type": "tool_use", "id": fmt.Sprintf("toolu_%d", i), "name": "read_file", "input": map[string]any{"path": fmt.Sprintf("/tmp/file_%d.txt", i), "api_key": "sk-test-secret-12345678"}},
			},
		})
	}
	var tools []map[string]any
	for i := 0; i < 20; i++ {
		tools = append(tools, map[string]any{
			"name":        fmt.Sprintf("tool_%d", i),
			"description": fmt.Sprintf("Tool %d description with some text and parameters.", i),
			"input_schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "query string"},
				},
			},
		})
	}
	b, _ := json.Marshal(map[string]any{
		"model":    "claude-sonnet-4-5",
		"messages": msgs,
		"tools":    tools,
	})
	return b
}

func BenchmarkMaskJSON(b *testing.B) {
	body := benchmarkPayload()
	o := Options{Secrets: true, Personal: true}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _ = MaskJSON(body, o)
	}
}

func BenchmarkScrubJSON(b *testing.B) {
	body := benchmarkPayload()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = ScrubJSON(body)
	}
}
