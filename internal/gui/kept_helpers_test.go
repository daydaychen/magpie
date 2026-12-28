package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// keptMux is the Context tab's routes.
func keptMux(t *testing.T) *http.ServeMux {
	prev := served.Swap(nil)
	t.Cleanup(func() { served.Store(prev) })
	mux := http.NewServeMux()
	contextRoutesAPI(mux)
	return mux
}

func getJSON(t *testing.T, mux *http.ServeMux, url string, v any) {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", url, nil))
	if rec.Code != 200 {
		t.Fatalf("%s: %d %s", url, rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatal(err)
	}
}
