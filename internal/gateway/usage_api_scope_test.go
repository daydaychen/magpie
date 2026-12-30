package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The summary and the request ledger both count only the gateway's own
// calls now: no session files are read.
func TestUsageSummaryAndRequestsAreGatewayOnly(t *testing.T) {
	fresh(t)
	now := time.Now()
	usage.Append(usage.Record{
		Time: now.Add(-time.Minute), Agent: "local", Provider: "relay", Model: "gateway-model",
		Input: 10, Output: 2, Status: 200, Session: "mixed-session",
	})
	handler := lanGuard(New().Handler())
	get := func(path string, into any) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.RemoteAddr = "127.0.0.1:5000"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, response.Body.String())
		}
	}

	var summary usageapi.Usage
	get("/v1/magpie/usage?period=all", &summary)
	if summary.Calls != 1 || len(summary.Agents) != 1 || summary.Agents[0].ID != "local" {
		t.Fatalf("summary: %+v", summary)
	}
	if len(summary.Sessions) != 1 || summary.Sessions[0].Agent != "local" {
		t.Fatalf("summary sessions: %+v", summary.Sessions)
	}

	var ledger usageapi.Ledger
	get("/v1/magpie/usage/requests?period=all&q=mixed-session&limit=1", &ledger)
	if ledger.Total != 1 || ledger.Calls != 1 {
		t.Fatalf("totals: total=%d calls=%d", ledger.Total, ledger.Calls)
	}
	if len(ledger.Rows) != 1 {
		t.Fatalf("limit=1 returned %d rows", len(ledger.Rows))
	}
	agents := map[string]int{}
	for _, share := range ledger.By["agent"] {
		agents[share.ID] = share.Calls
	}
	if agents["local"] != 1 || len(agents) != 1 {
		t.Fatalf("agent split: %+v", ledger.By["agent"])
	}
}
