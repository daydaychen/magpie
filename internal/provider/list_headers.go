package provider

import (
	"context"
	"maps"
	"slices"
	"strings"
)

// listHeadersAt are the headers p's model list at u is asked with: its
// sent headers, and at OpenCode's gateway a session of the list's own
// (OpenCodeSession), unless the user set one on the provider.
func (p Provider) listHeadersAt(u string) map[string]string {
	h := p.SentHeaders(context.Background())
	if !OpenCodeURL(u) {
		return h
	}
	for k := range h {
		if strings.EqualFold(k, "x-opencode-session") {
			return h
		}
	}
	h = maps.Clone(h)
	if h == nil {
		h = map[string]string{}
	}
	id := openCodeSession("")
	h["X-Opencode-Session"], h["X-Opencode-Session-Id"] = id, id
	// as OpenCode 2 asks its gateway (#3491), unless the user set their own
	if !slices.ContainsFunc(slices.Collect(maps.Keys(h)), func(k string) bool { return strings.EqualFold(k, "User-Agent") }) {
		h["User-Agent"] = OpenCodeUserAgent()
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(h)), func(k string) bool { return strings.EqualFold(k, "x-opencode-client") }) {
		h["X-Opencode-Client"] = "cli"
	}
	return h
}
