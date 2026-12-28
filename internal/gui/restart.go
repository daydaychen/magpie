package gui

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/update"
)

// runStarted is when this run of magpie started: /api/update's run.
var runStarted = time.Now().UnixNano()

// restartArranged is set once a replacement process is arranged, so the
// quit into it leaves the connected agents on magpie (#7069).
var restartArranged atomic.Bool

// canElevate is update.CanElevate; tests stand in for it.
var canElevate = update.CanElevate

// mainShown is whether w's main window is shown.
func mainShown(w Windows) bool {
	s, ok := w.(interface{ MainShown() bool })
	return ok && s.MainShown()
}

// leave quits magpie.
func leave(quit func()) { quit() }

// bundleOf and executable are update.Bundle and update.Executable; tests
// stand in for them.
var (
	bundleOf       = update.Bundle
	executable     = update.Executable
	relaunchBinary = update.RelaunchBinary
)

// restartSelfNow arranges for this magpie to start again once it is gone;
// the caller then quits (leave). magpie web runs again in its own place
// (Web.Wait). False when it can't: the caller runs on.
func restartSelfNow(web, window bool, view string) bool {
	unmarkQuietRestart() // one asked for comes to the front
	if web {
		webReexec.Store(true)
		return true
	}
	bundle := bundleOf()
	exe := ""
	if bundle == "" {
		var err error
		if exe, err = executable(); err != nil {
			log.Println("restart:", err)
			return false
		}
	}
	// the Mac's always opens its window
	if bundle != "" {
		window = true
	}
	var err error
	if bundle != "" {
		err = update.Relaunch(bundle, window, false)
	} else {
		err = relaunchBinary(exe, "", window, view)
	}
	if err != nil {
		// nothing would open it again: it runs on, and the page says so
		log.Println("restart:", err)
		return false
	}
	restartArranged.Store(true)
	return true
}

// restartAppFrom is restartSelfNow for a page: the app's, a browser's on
// the app's page (the app restarts, its window back if it was up), or
// magpie web's (it runs again in its place). view is the tab the window's
// page is on, to come back to it.
func restartAppFrom(w Windows, view string) (Windows, bool) {
	if a, ok := w.(appWebHost); ok {
		return a.app, restartSelfNow(false, mainShown(a.app), "")
	}
	return w, restartSelfNow(ownWeb(w), view != "" || mainShown(w), view)
}

func restartRoutes(mux *http.ServeMux, w Windows) {
	mux.HandleFunc("POST /api/restart", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			View string `json:"view"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in) // nothing sent: no tab to come back to
		app, ok := restartAppFrom(w, in.View)
		if !ok {
			fail(rw, errors.New("magpie couldn't start again: quit it and open it again"))
			return
		}
		rw.WriteHeader(http.StatusNoContent)
		go leave(app.Quit)
	})
}
