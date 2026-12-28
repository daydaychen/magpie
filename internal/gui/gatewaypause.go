package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
)

// Pausing the gateway: Pause stops the gateway listening, and Resume serves
// it again. The pause is kept in gateway-paused.json, this computer's alone
// (no backup or sync carries it), so a magpie started again, or one
// updated, stays paused, and nothing starts the gateway meanwhile
// (serveGatewayLocked): not the watch for a gateway gone, a port change, the
// Gateway page's Start (which resumes) nor a handover. It is the app's own:
// magpie web is a server whose job is the gateway.

// pausable says this process may pause its gateway: the app's (Run).
var pausable atomic.Bool

// pauseMu keeps one pause or resume at a time.
var pauseMu sync.Mutex

// onPaused tells the tray's menu the gateway was paused or resumed; set
// by the process that has the tray.
var onPaused func()

// pauseFile is gateway-paused.json.
type pauseFile struct{}

func pausePath() string { return filepath.Join(settings.Dir(), "gateway-paused.json") }

// gatewayPaused says whether this process's gateway is paused. A file that
// is there but can't be read or parsed is a pause.
func gatewayPaused() (bool, []string) {
	if !pausable.Load() {
		return false, nil
	}
	b, err := os.ReadFile(pausePath())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	var f pauseFile
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		log.Println("gateway pause:", err)
	}
	return true, nil
}

// pausedNow is gatewayPaused's first answer.
func pausedNow() bool { p, _ := gatewayPaused(); return p }

// pauseJSON is how a pause or resume went: Paused is the state after it;
// Error says what went wrong; Fix is a resume's gateway that couldn't listen.
type pauseJSON struct {
	Paused bool            `json:"paused"`
	Error  string          `json:"error,omitempty"`
	Fix    *gatewayFixJSON `json:"fix,omitempty"`
}

// pauseGateway stops the gateway this process serves.
func pauseGateway() pauseJSON {
	pauseMu.Lock()
	defer pauseMu.Unlock()
	if p, _ := gatewayPaused(); p {
		return pauseJSON{Paused: true}
	}
	if !pausable.Load() {
		return pauseJSON{Error: "only the app pauses its gateway"}
	}
	b, _ := json.Marshal(pauseFile{})
	err := os.MkdirAll(filepath.Dir(pausePath()), 0o755)
	if err == nil {
		err = edit.WriteAtomic(pausePath(), b)
	}
	if err != nil {
		return pauseJSON{Error: err.Error()}
	}
	gatewayMu.Lock()
	stopServedLocked()
	gatewayMu.Unlock()
	log.Printf("gateway: paused")
	if onPaused != nil {
		onPaused()
	}
	return pauseJSON{Paused: true}
}

// stopServedLocked stops the gateway this process serves and waits until
// it has; under gatewayMu.
func stopServedLocked() {
	gw := served.Load()
	if gw == nil {
		return
	}
	if servedRun.stop != nil {
		servedRun.stop()
		<-servedRun.done
	}
	served.CompareAndSwap(gw, nil)
}

// resumeGateway serves the gateway again. A gateway that can't listen keeps
// the pause, with what holds the port.
func resumeGateway() pauseJSON {
	pauseMu.Lock()
	defer pauseMu.Unlock()
	p, _ := gatewayPaused()
	if !p {
		return pauseJSON{}
	}
	if err := os.Remove(pausePath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return pauseJSON{Paused: true, Error: err.Error()}
	}
	gatewayMu.Lock()
	out := startHere()
	gatewayMu.Unlock()
	if !out.OK {
		b, _ := json.Marshal(pauseFile{})
		_ = edit.WriteAtomic(pausePath(), b)
		return pauseJSON{Paused: true, Fix: &out}
	}
	log.Printf("gateway: resumed")
	if onPaused != nil {
		onPaused()
	}
	return pauseJSON{}
}

// gatewayPauseRoutes: POST /api/gateway/pause {"on": true|false}.
func gatewayPauseRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/gateway/pause", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.On {
			writeJSON(rw, pauseGateway())
		} else {
			writeJSON(rw, resumeGateway())
		}
	})
}

var _ = fmt.Sprintf
