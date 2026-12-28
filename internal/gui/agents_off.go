package gui

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/yetone/magpie/internal/provider"
)

// The models turned off for agents on the Gateway page's model list
// (provider.AgentsOff): left out of every agent's lists at once, still
// served through a routing group or a request that names them.

// agentsOffJSON is what the Gateway page's list draws its switches from.
type agentsOffJSON struct {
	// Off are the models turned off for agents, by catalog id
	Off []string `json:"off"`
	// Keep is, by catalog id, an agent set to a model, which can't be
	// turned off while it is
	Keep map[string]string `json:"keep,omitempty"`
}

// agentsOffState is the set, for the page.
func agentsOffState() agentsOffJSON {
	out := agentsOffJSON{Off: []string{}, Keep: map[string]string{}}
	for id := range provider.AgentsOff() {
		out.Off = append(out.Off, id)
	}
	slices.Sort(out.Off)
	return out
}

func agentsOffAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agents-off", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		writeJSON(rw, agentsOffState())
	})
	// ids are turned off for agents, or back on (off false)
	mux.HandleFunc("POST /api/agents-off", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs []string
			Off bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := provider.SetAgentsOff(in.IDs, in.Off); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, agentsOffState())
	})
}
