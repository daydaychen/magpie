package gateway

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"

	"github.com/yetone/magpie/internal/access"
)

// A gateway key held to some MCP servers and tools (access.Key.MCP,
// wakaka on Discord) is held to them on every route that reaches one:
//
//   - magpie's own servers (web search, image recognition, image
//     generation, Magpie Browser, the plugin tools) and the hub all answer
//     through serveMCP, which refuses a server the key may not use, leaves
//     the tools it may not use out of tools/list and refuses a tools/call
//     of one (mcpKeyServe);
//   - the hub's tools are of the Library's servers, so it holds each to
//     the key by the server behind it: hubServersOf and hubTools leave out
//     what the key may not use, and hubMCPRun, which every hub call goes
//     through, refuses it;
//   - the relays, /mcp/<name> (a remote server magpie signed in to) and
//     /mcp/run/<name> (a command magpie runs), pass the server's own
//     messages on, so mcpKeyGuard reads the request for a tools/call and
//     the answer for a tools/list (mcpToolsFilter);
//   - OwnMCPPath lists only the servers the key may use.

// hubServerName is what serveMCP names the hub by; its tools are the
// Library's servers', which the hub holds to the key itself.
const hubServerName = "magpie"

// keyMCPServerRefused is what a key is told of a server it may not use.
func keyMCPServerRefused(who access.Identity, server string) string {
	return "the gateway key " + quoteName(who.KeyName) + " may not use the MCP server " + server + ": its owner picks the MCP servers it may use in Gateway → Gateway keys"
}

// keyMCPToolRefused is what a key is told of a tool it may not use.
func keyMCPToolRefused(who access.Identity, server, tool string) string {
	return "the gateway key " + quoteName(who.KeyName) + " may not use the tool " + tool + " of the MCP server " + server + ": its owner picks the MCP tools it may use in Gateway → Gateway keys"
}

func quoteName(s string) string { return "\"" + s + "\"" }

// mcpCallName is the tool a tools/call names.
func mcpCallName(params json.RawMessage) string {
	var p struct {
		Name string `json:"name"`
	}
	json.Unmarshal(params, &p)
	return p.Name
}

// mcpKeyServe is whether serveMCP may answer r for server at all: a key
// held to MCP servers that may not use it is refused, and told so.
func mcpKeyServe(w http.ResponseWriter, r *http.Request, server string) bool {
	if server == hubServerName {
		return true
	}
	who := access.Caller(r.Context())
	if ok, _ := who.MCPServer(server); ok {
		return true
	}
	log.Printf("refused %s %s: gateway key %q may not use the MCP server %s", r.Method, r.URL.Path, who.KeyName, server)
	http.Error(w, keyMCPServerRefused(who, server), http.StatusForbidden)
	return false
}

// mcpKeyCall is the JSON-RPC error a tools/call of server is refused
// with for r's key; nil when it may run. The hub's calls are held by the
// server behind each (hubMCPRun).
func mcpKeyCall(r *http.Request, server string, m mcpMessage) map[string]any {
	if server == hubServerName {
		return nil
	}
	who := access.Caller(r.Context())
	if tool := mcpCallName(m.Params); !who.MCPAllows(server, tool) {
		return map[string]any{"code": -32602, "message": keyMCPToolRefused(who, server, tool)}
	}
	return nil
}

// mcpKeyList is result, a tools/list's of server, without the tools r's
// key may not use.
func mcpKeyList(r *http.Request, server string, result any) any {
	if server == hubServerName {
		return result
	}
	who := access.Caller(r.Context())
	if _, every := who.MCPServer(server); every {
		return result
	}
	b, err := json.Marshal(map[string]any{"result": result})
	if err != nil {
		return map[string]any{"tools": []any{}}
	}
	out, changed := keepTools(b, func(tool string) bool { return who.MCPAllows(server, tool) })
	if !changed {
		return result
	}
	var m struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(out, &m) != nil {
		return map[string]any{"tools": []any{}}
	}
	return m.Result
}

// keepTools is b, a JSON-RPC message or a batch of them, with each
// result's tools (a tools/list's answer) cut to those keep names, and
// whether anything was cut. A tools list that can't be read is none.
func keepTools(b []byte, keep func(string) bool) ([]byte, bool) {
	t := bytes.TrimSpace(b)
	if len(t) > 0 && t[0] == '[' {
		var msgs []json.RawMessage
		if json.Unmarshal(t, &msgs) != nil {
			return b, false
		}
		changed := false
		for i, m := range msgs {
			if out, ok := keepTools(m, keep); ok {
				msgs[i], changed = out, true
			}
		}
		if !changed {
			return b, false
		}
		out, err := json.Marshal(msgs)
		if err != nil {
			return []byte("[]"), true
		}
		return out, true
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(t, &m) != nil || len(m["result"]) == 0 {
		return b, false
	}
	var res map[string]json.RawMessage
	if json.Unmarshal(m["result"], &res) != nil {
		return b, false
	}
	raw, ok := res["tools"]
	if !ok {
		return b, false
	}
	var tools []json.RawMessage
	json.Unmarshal(raw, &tools)
	kept := make([]json.RawMessage, 0, len(tools))
	for _, tool := range tools {
		var named struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(tool, &named) == nil && named.Name != "" && keep(named.Name) {
			kept = append(kept, tool)
		}
	}
	if len(kept) == len(tools) && len(tools) > 0 || string(bytes.TrimSpace(raw)) == "[]" {
		return b, false
	}
	res["tools"], _ = json.Marshal(kept)
	m["result"], _ = json.Marshal(res)
	out, err := json.Marshal(m)
	if err != nil {
		return b, false
	}
	return out, true
}
