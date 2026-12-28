package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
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

type quitCount struct {
	Windows
	quits atomic.Int32
}

func (q *quitCount) Quit()           { q.quits.Add(1) }
func (q *quitCount) MainShown() bool { return false }

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal(what)
}
