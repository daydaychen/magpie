package provider

// Schema and tool-name helpers for Responses bodies sent to backends that
// take only flat tool names and an object at the root of a tool's input
// schema (Grok's backend, Copilot's grok-4.7, Anthropic's models behind
// Factory).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// liteNamespace is the namespace Codex's Responses Lite groups its own
// functions in, which Codex reads as none at all.
const liteNamespace = "functions"

// FlatName is the name a namespaced tool is offered to a model under, which
// takes one flat name: namespace__name, as Codex names an MCP server's tools.
// A name longer than the 64 characters APIs allow is cut and made unique by
// a hash of the whole.
func FlatName(namespace, name string) string {
	flat := namespace + "__" + name
	if len(flat) <= 64 {
		return flat
	}
	sum := sha256.Sum256([]byte(namespace + "\x00" + name))
	return flat[:55] + "_" + hex.EncodeToString(sum[:4])
}

// grokFlat is a namespace's functions, each under its flat name; what else
// it holds, a freeform tool, Grok's backend wouldn't take either.
func grokFlat(ns map[string]any) []any {
	space, _ := ns["name"].(string)
	nested, _ := ns["tools"].([]any)
	var out []any
	for _, n := range nested {
		nm, _ := n.(map[string]any)
		name, _ := nm["name"].(string)
		if nm == nil || nm["type"] != "function" || name == "" {
			continue
		}
		if space != "" && space != liteNamespace {
			nm["name"] = FlatName(space, name)
		}
		out = append(out, nm)
	}
	return out
}

// objectRoot makes a function's parameters an object at the root, which
// Grok's backend wants ("tool parameter root must be an object type"):
// Codex's codex_app automation_update takes an anyOf of objects (Fate on
// Discord). It reports whether it changed anything.
func objectRoot(fn map[string]any) bool {
	ps, _ := fn["parameters"].(map[string]any)
	return ps != nil && ObjectRoot(ps)
}

// ObjectRoot makes a tool's input schema a plain object at the root, with
// no anyOf, oneOf or allOf there: Grok's backend wants one, and so do
// Anthropic's models behind Factory ("input_schema does not support
// oneOf, allOf, or anyOf at the top level", #646). allOf's branches are
// all merged, properties and required alike. Of anyOf's and oneOf's object
// branches the properties are merged, a field each of them requires stays
// required, and the other branches go. A branch that is a union itself, as
// zod writes a discriminated union inside another (Codex desktop's
// automation_update, #1271), is folded the same way first, so its fields
// are kept; a field the branches give different schemas takes any of them.
// It reports whether it changed anything.
func ObjectRoot(ps map[string]any) bool {
	return objectRootIn(ps, ps, 0)
}

// objectRootIn is ObjectRoot on ps, a schema whose local $refs name root's
// $defs; depth bounds how far unions inside unions are followed.
func objectRootIn(root, ps map[string]any, depth int) bool {
	_, any1 := ps["anyOf"]
	_, one := ps["oneOf"]
	_, all := ps["allOf"]
	if ps["type"] == "object" && !any1 && !one && !all {
		return false
	}
	props, _ := ps["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	var required []any
	if r, ok := ps["required"].([]any); ok {
		required = r
	}
	list, _ := ps["allOf"].([]any)
	for _, b := range list {
		bm, _ := b.(map[string]any)
		if bm = grokRef(root, bm); bm == nil {
			continue
		}
		bp, _ := bm["properties"].(map[string]any)
		for k, v := range bp {
			if _, ok := props[k]; !ok {
				props[k] = v
			}
		}
		br, _ := bm["required"].([]any)
		required = append(required, br...)
	}
	delete(ps, "allOf")
	var branches []map[string]any
	for _, k := range []string{"anyOf", "oneOf"} {
		list, _ := ps[k].([]any)
		for _, b := range list {
			bm, _ := b.(map[string]any)
			if bm = grokRef(root, bm); bm == nil {
				continue
			}
			if nestedUnion(bm) && depth < 8 {
				// folded on a copy: the branch may be a $def others name
				bm = maps.Clone(bm)
				objectRootIn(root, bm, depth+1)
			}
			if _, has := bm["properties"]; bm["type"] != "object" && !has {
				continue
			}
			branches = append(branches, bm)
		}
		delete(ps, k)
	}
	// a field every branch requires stays required, beside the root's and
	// allOf's own, which no branch can drop
	var common []any
	// the schemas the branches give a field the root doesn't define
	from := map[string][]any{}
	var order []string
	for i, b := range branches {
		bp, _ := b["properties"].(map[string]any)
		for _, k := range slices.Sorted(maps.Keys(bp)) {
			if _, own := props[k]; own {
				continue
			}
			if _, seen := from[k]; !seen {
				order = append(order, k)
			}
			from[k] = appendDistinct(from[k], bp[k])
		}
		br, _ := b["required"].([]any)
		if i == 0 {
			common = append(common, br...)
			continue
		}
		in := map[any]bool{}
		for _, r := range br {
			in[r] = true
		}
		kept := common[:0]
		for _, r := range common {
			if in[r] {
				kept = append(kept, r)
			}
		}
		common = kept
	}
	for _, k := range order {
		if vs := from[k]; len(vs) == 1 {
			props[k] = vs[0]
		} else {
			props[k] = map[string]any{"anyOf": vs}
		}
	}
	seen := map[string]bool{}
	var merged []any
	for _, r := range append(required, common...) {
		if name, ok := r.(string); ok {
			if seen[name] {
				continue
			}
			seen[name] = true
		}
		merged = append(merged, r)
	}
	required = merged
	ps["type"] = "object"
	ps["properties"] = props
	if len(required) > 0 {
		ps["required"] = required
	} else {
		delete(ps, "required")
	}
	return true
}

// nestedUnion reports whether a branch of a union is a union itself.
func nestedUnion(b map[string]any) bool {
	for _, k := range []string{"anyOf", "oneOf", "allOf"} {
		if _, ok := b[k]; ok {
			return true
		}
	}
	return false
}

// appendDistinct adds v to vs unless one there is the same schema.
func appendDistinct(vs []any, v any) []any {
	vb, _ := json.Marshal(v)
	for _, w := range vs {
		if wb, _ := json.Marshal(w); bytes.Equal(vb, wb) {
			return vs
		}
	}
	return append(vs, v)
}

// grokRef is a branch of a schema, or what its local $ref names in the
// schema's $defs or definitions.
func grokRef(root, b map[string]any) map[string]any {
	ref, _ := b["$ref"].(string)
	if ref == "" {
		return b
	}
	for _, k := range []string{"$defs", "definitions"} {
		if name, ok := strings.CutPrefix(ref, "#/"+k+"/"); ok {
			defs, _ := root[k].(map[string]any)
			d, _ := defs[name].(map[string]any)
			return d
		}
	}
	return nil
}

// flatCall names a call to a namespaced tool, or a tool_choice of one, by
// the flat name it was offered under, and reports whether it was one.
func flatCall(it map[string]any) bool {
	space, ok := it["namespace"].(string)
	if !ok {
		return false
	}
	delete(it, "namespace")
	if name, _ := it["name"].(string); name != "" && space != "" && space != liteNamespace {
		it["name"] = FlatName(space, name)
	}
	return true
}

// GrokFlatBody is a Responses body with Codex's namespaced functions flat
// (namespace__name) and every function's parameters an object at the root,
// the two things Grok's backend turns a request away over wherever it is
// served (Copilot's grok-4.7, #4374), and nothing else: tool types, reasoning
// and the rest go as they came. The model's call to a flat name is given its
// namespace back by the gateway (namespacedIn).
func GrokFlatBody(body []byte) []byte {
	if !bytes.Contains(body, []byte(`"namespace"`)) && !bytes.Contains(body, []byte(`"anyOf"`)) && !bytes.Contains(body, []byte(`"oneOf"`)) && !bytes.Contains(body, []byte(`"allOf"`)) {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil || m == nil {
		return body
	}
	dirty := false
	if tools, ok := m["tools"].([]any); ok {
		var out []any
		for _, t := range tools {
			tm, _ := t.(map[string]any)
			switch {
			case tm != nil && tm["type"] == "namespace":
				dirty = true
				for _, f := range grokFlat(tm) {
					if fm, ok := f.(map[string]any); ok {
						objectRoot(fm)
					}
					out = append(out, f)
				}
			case tm != nil && tm["type"] == "function":
				if objectRoot(tm) {
					dirty = true
				}
				out = append(out, t)
			default:
				out = append(out, t)
			}
		}
		m["tools"] = out
	}
	if tc, ok := m["tool_choice"].(map[string]any); ok && flatCall(tc) {
		dirty = true
	}
	input, _ := m["input"].([]any)
	for _, it := range input {
		if im, ok := it.(map[string]any); ok && flatCall(im) {
			dirty = true
		}
	}
	if !dirty {
		return body
	}
	b, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return b
}

// wbRestrictedWords are WorkBuddy's words for an account it restricted, in
// English and Chinese.
var wbRestrictedWords = lazyre.New(`(?i)account has been restricted due to unusual activity|账号存在异常行为|帳號存在異常行為`)

// wbRestrictedCode is WorkBuddy's code for an account it restricted.
const wbRestrictedCode = 11140

// WBRestricted says body is WorkBuddy's refusal of a restricted account:
// its code 11140 (top level, or under data or error, as a number or a
// string), or its displayMsg's words. Only for a WorkBuddy answer: another
// vendor's 11140 is its own.
func WBRestricted(status int, body []byte) bool {
	if status < 400 {
		return false
	}
	var v map[string]any
	if json.Unmarshal(body, &v) == nil {
		codes := []any{v["code"]}
		for _, k := range []string{"data", "error"} {
			if in, ok := v[k].(map[string]any); ok {
				codes = append(codes, in["code"])
			}
		}
		for _, c := range codes {
			switch c := c.(type) {
			case float64:
				if c == wbRestrictedCode {
					return true
				}
			case string:
				if c == strconv.Itoa(wbRestrictedCode) {
					return true
				}
			}
		}
	}
	return wbRestrictedWords.Match(body)
}
