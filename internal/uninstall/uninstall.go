// Package uninstall takes magpie off this computer: `magpie uninstall` and
// Settings › Uninstall magpie.
//
// It removes what magpie registered with the system, then its own files.
// What it leaves: the magpie executable itself (a running program can't
// delete itself everywhere, and the user put it there).
package uninstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/daemon"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/update"
)

// Done is one thing uninstalling did, or couldn't.
type Done struct {
	What string `json:"what"`
	Err  string `json:"error,omitempty"`
}

// Report is what Run did.
type Report struct {
	System []Done `json:"system"`
	Data   []Done `json:"data"`
	// Exe is the magpie executable, left where it is
	Exe string `json:"exe"`
}

// Failed says whether anything couldn't be done.
func (r *Report) Failed() bool {
	for _, l := range [][]Done{r.System, r.Data} {
		for _, d := range l {
			if d.Err != "" {
				return true
			}
		}
	}
	return false
}

// what Run asks of the system; the tests put fakes in
var (
	removeService = func() error {
		err := daemon.Uninstall()
		if errors.Is(err, daemon.ErrUnsupported) {
			return nil
		}
		return err
	}
	removeScheme  = unregisterScheme
	endPII        = pii.Remove
	forgetInstall = update.ForgetInstallDir
	executable    = os.Executable
)

// System removes what magpie registered with the system: its background
// service, opening at login, its Start menu shortcut and links.
func System(r *Report) {
	exe, _ := executable()
	for _, s := range []struct {
		what string
		do   func() error
	}{
		{"background service", removeService},
		{"magpie:// links", func() error { return removeScheme(exe) }},
		{"privacy model's helper", endPII},
		// Windows: the folder chosen to install in, so a download opened
		// after this asks again
		{"install folder record", forgetInstall},
	} {
		d := Done{What: s.what}
		if err := s.do(); err != nil {
			d.Err = err.Error()
		}
		r.System = append(r.System, d)
	}
}

// Folders are magpie's own folders Data removes.
func Folders() []string {
	home, _ := os.UserHomeDir()
	var remove []string
	add := func(p string) {
		if removable(p, home) && !slices.Contains(remove, p) {
			remove = append(remove, p)
		}
	}
	cfg := appdir.Config()
	add(cfg)
	add(appdir.Cache())
	if c, err := appdir.SystemCache(); err == nil {
		add(c)
	}
	add(appdir.WebView())
	add(claudecode.Root())
	for _, p := range webData() {
		add(p)
	}
	// a folder inside another is removed with it
	var out []string
	for _, p := range remove {
		if !slices.ContainsFunc(remove, func(q string) bool { return q != p && within(p, q) }) {
			out = append(out, p)
		}
	}
	return out
}

// Data removes magpie's own files: settings, providers, sign-ins kept by
// magpie, usage, caches.
func Data(r *Report) {
	for _, p := range Folders() {
		d := Done{What: p}
		if err := os.RemoveAll(p); err != nil {
			d.Err = err.Error()
		}
		r.Data = append(r.Data, d)
	}
}

// Run uninstalls magpie: the system, then its files. The app runs Data
// itself once it has quit (WebView2 holds its folder open while it runs),
// so it calls System only.
func Run(ctx context.Context) *Report {
	r := &Report{}
	// the service first: one still serving would put magpie back
	System(r)
	Data(r)
	r.Exe, _ = executable()
	return r
}

// KeepData is Run without Data: magpie's service, login item and shortcuts
// removed, with its settings, providers and usage kept for a magpie
// installed again.
func KeepData(ctx context.Context) *Report {
	r := &Report{}
	System(r)
	r.Exe, _ = executable()
	return r
}

// AfterExit waits for process pid to end, for up to wait, then removes
// magpie's files: what the app starts as it quits.
func AfterExit(pid int, wait time.Duration) *Report {
	until := time.Now().Add(wait)
	for update.Alive(pid) && time.Now().Before(until) {
		time.Sleep(200 * time.Millisecond)
	}
	r := &Report{}
	Data(r)
	return r
}

// startAfter starts cmd outside this process, which it outlives; the
// tests put a fake in
var startAfter = func(cmd *exec.Cmd) error {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	detach(cmd)
	return proc.StartReaped(cmd)
}

// DataAfterExit starts `magpie uninstall --data-after <this pid>`, which
// removes magpie's files once this process, the app, has quit: the app's
// half of Run after Agents and System.
func DataAfterExit() error {
	exe, err := executable()
	if err != nil {
		return err
	}
	return startAfter(proc.Command(exe, "uninstall", "--data-after", strconv.Itoa(os.Getpid())))
}

// removable says whether p can be one of magpie's folders: never one
// that holds more than magpie's, as the home, a root or a relative path
// would, from a variable set to one.
func removable(p, home string) bool {
	return p != "" && filepath.IsAbs(p) && filepath.Dir(p) != p && (home == "" || !within(home, p))
}

// within says whether p is dir or inside it.
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Says is the report as lines, for the terminal and the app's log.
func (r *Report) Says() []string {
	var out []string
	line := func(kind string, d Done) {
		if d.Err != "" {
			out = append(out, fmt.Sprintf("! %s %s: %s", kind, d.What, d.Err))
		} else {
			out = append(out, fmt.Sprintf("✓ %s %s", kind, d.What))
		}
	}
	for _, d := range r.System {
		line("removed", d)
	}
	for _, d := range r.Data {
		line("deleted", d)
	}
	return out
}
