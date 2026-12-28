package gui

import (
	"errors"
	"math"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// letGoStats lets go of what the pages' reads kept: a range being read
// puts it off; it says whether they went.
func letGoStats() bool {
	sessions.ForgetKeptRanges()
	// what every range's gateway sessions are read out of, built for them
	usage.ForgetGatewaySessions()
	return true
}

// forgetStats drops the Usage page's session stats memo, so the next read
// builds it again.
func forgetStats() {}

// coldTurn is h taking its turn; no warm-up runs in this fork, so every
// page goes at once.
func coldTurn(h http.HandlerFunc) http.HandlerFunc { return h }

// underTightGC runs fn letting the heap grow by a tenth of what it holds,
// or by tightGCRoom when that is more (tightPercent), before a
// collection, not Go's default of all of it, and then puts back
// what was set; a GOGC the user set lower, or off, is kept. The usage
// page's read of the whole history holds every row of it at once (~270 MB
// live for 390k calls), and a cold start that rests at ~200 MB peaked at
// 555–587 MB in Activity Monitor there; under a quarter, 410–438 MB. That read
// and Codex's effort, which reads the whole ledger again while the page
// still holds its rows, run under it: the warm-up as a whole did too for
// ~11 s more CPU.
//
// It sets no memory limit. It held the memory Go asked of the system to
// what it held when fn began, and a cold start then reached the limit
// with the heap all live: from ~11 s to ~24 s it collected every ~160 ms,
// a core's worth, 3:39 of CPU in its first 60 s for 390k calls and 1166
// collections. Without it, 2:03–2:06 and 618, and the footprint's peak
// the same, 835–863 MB against 855 (#2278).
func underTightGC(fn func()) {
	defer tightenGC()()
	fn()
}

// tightGC is what the reads under a tight GC hold: the first to begin sets
// it, and the last to end puts back what was set before it. Each read
// putting back what it found let two at once leave GOGC tight for good,
// when the first to begin ended before the second.
var tightGC struct {
	sync.Mutex
	n      int  // reads under it
	was    int  // GOGC before the first
	hooked bool // a retightenGC is waiting for the next collection
	steady bool // steadyGCStart has run: retightenGC sets steadyPercent between reads
	procs  bool // the first read narrowed GOMAXPROCS (narrowProcs); the last widens it
}

// tightenGC begins a read under a tight GC; undo ends it.
func tightenGC() (undo func()) {
	tightGC.Lock()
	defer tightGC.Unlock()
	if tightGC.n == 0 {
		was := debug.SetGCPercent(tightGCPercent)
		if was < tightGCPercent {
			debug.SetGCPercent(was)
		}
		tightGC.was = was
		tightGC.procs = narrowProcs()
		if tightGCRoom > 0 && !tightGC.hooked {
			tightGC.hooked = true
			afterNextGC(retightenGC)
		}
	}
	tightGC.n++
	return sync.OnceFunc(func() {
		tightGC.Lock()
		defer tightGC.Unlock()
		if tightGC.n--; tightGC.n == 0 {
			debug.SetGCPercent(tightGC.was)
			if tightGC.procs {
				tightGC.procs = false
				runtime.SetDefaultGOMAXPROCS()
			}
		}
	})
}

// tightProcs is the GOMAXPROCS a read under a tight GC runs with. A
// collection every few MB wakes a thread on each idle P to mark (Go's idle
// mark workers) and, with the reads' own workers, keeps them spinning
// between: on an 18-core Mac a rebuild of the request index (a new catalog
// price) spent ~2 s in pthread_cond_signal, ~1 s in usleep and ~0.5 s in
// pthread_kill of its ~16 s. The reads use four workers each
// (prefetchEach) or up to eight (decodeCache), and gain nothing from more.
const tightProcs = 4

// narrowProcs sets GOMAXPROCS to tightProcs, when it is more and the user
// set none (GOMAXPROCS in the environment is theirs), and reports whether
// it did: the last read under a tight GC then puts back Go's default.
func narrowProcs() bool {
	if os.Getenv("GOMAXPROCS") != "" || runtime.GOMAXPROCS(0) <= tightProcs {
		return false
	}
	runtime.GOMAXPROCS(tightProcs)
	return true
}

// tightGCPercent is a tenth. Under a quarter, a first start's footprint
// peaked at 390–397 MB, and a start with its caches at 304–321 MB, on a
// live heap of ~280 MB and ~250 MB: each read, and the window's polls
// beside it, let the heap grow by ~70 MB first. Under a tenth, 350–352
// MB and 271–275 MB, for ~20% more CPU in the first start's minute and
// ~2 s a minute of polls asking ten answers every 5 s (#2278).
const tightGCPercent = 10

// tightGCRoom is the least a tight GC lets the heap grow by before a
// collection. A tenth of a small heap is a few MB: a first start's reads
// began on a ~50 MB heap and allocate ~400 MB a second, so it collected
// ~28 times a second, 2,205 times in its first 78 s, and the collections
// were 69–72 s of its ~4:10 of CPU (#2278). With this room a heap of
// over 320 MB is held to a tenth still; one below grows by 32 MB. 0 in
// tests, whose GOGC is read as tightGCPercent while a read is under it.
var tightGCRoom = func() int64 {
	if testing.Testing() {
		return 0
	}
	return 32 << 20
}()

// tightPercent is the GOGC a tight GC sets on a live heap of live bytes:
// tightGCPercent, or enough for tightGCRoom, never above was, what was
// set before (off stays off).
func tightPercent(live int64, was int) int {
	p := tightGCPercent
	if live > 0 && tightGCRoom > 0 {
		p = max(p, int(min(tightGCRoom*100/live, math.MaxInt32)))
	}
	if was < p {
		return was
	}
	return p
}

// retightenGC sets the GOGC for the heap the collection just left, while
// a read is under a tight GC, and waits for the next one.
func retightenGC() {
	tightGC.Lock()
	defer tightGC.Unlock()
	if tightGC.n == 0 && !tightGC.steady {
		tightGC.hooked = false
		return
	}
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() == metrics.KindUint64 {
		live := int64(s[0].Value.Uint64())
		if tightGC.n > 0 {
			debug.SetGCPercent(tightPercent(live, tightGC.was))
		} else {
			debug.SetGCPercent(steadyPercent(live))
		}
	}
	afterNextGC(retightenGC)
}

// steadyGCStart has the heap grow by a quarter of what it holds before a
// collection, or by steadyGCRoom when that is more, not Go's default of
// all of it, for the life of the process; a GOGC the user set is kept.
// A window resting on ~60 MB live polls /api/state, /api/drift and
// /api/providers, ~10 MB thrown away a round, so at the default its
// footprint peaked at 138 MB and under half at 107-108 MB. On a real
// account's history (~100 MB live) a quarter took the resting footprint
// from 171 to 146 MB and its peak from 200 to 166 MB, with 60 busy poll
// rounds at 5.14s of CPU against 5.12s. Reads under a tight GC still set
// their tenth while they run.
func steadyGCStart() {
	if os.Getenv("GOGC") != "" {
		return
	}
	tightGC.Lock()
	defer tightGC.Unlock()
	tightGC.steady = true
	if tightGC.n == 0 {
		debug.SetGCPercent(steadyPercent(0))
	}
	if !tightGC.hooked {
		tightGC.hooked = true
		afterNextGC(retightenGC)
	}
}

// steadyGCPercent is the quarter steadyGCStart lets the heap grow by.
const steadyGCPercent = 25

// steadyGCRoom is the least it grows by: a quarter of a small heap is a
// few MB, and a heap under 64 MB grows by 16 MB, never by more than Go's
// default.
const steadyGCRoom = 16 << 20

// steadyPercent is the GOGC steadyGCStart sets on a live heap of live
// bytes (0 before the first collection: steadyGCPercent).
func steadyPercent(live int64) int {
	p := steadyGCPercent
	if live > 0 {
		p = max(p, int(min(steadyGCRoom*100/live, 100)))
	}
	return p
}

// afterNextGC runs fn on the finalizer goroutine once the next collection
// has finished.
func afterNextGC(fn func()) {
	type tick struct{ _ *byte } // a pointer keeps it off the tiny allocator
	runtime.SetFinalizer(&tick{}, func(*tick) { go fn() })
}

// agentCommand is the shell line that starts a: its Launch where it has
// one (agy, Claude Science, Cursor Private Inference), else its own
// program, quoted; on Windows a PowerShell line, one in a WSL distro
// through wsl.exe; "" for one in a WSL distro elsewhere or with no
// program here (a desktop app). Nothing of the page's goes into it.
func agentCommand(a *agent.Agent) string {
	launch := ""
	if a.Launch != nil {
		launch = a.Launch()
	}
	return agentLine(a, launch, runtime.GOOS)
}

// codexOpensApp says whether Codex opens in the desktop app:
// the app where one is installed, unless the setting codexOpen asks for the
// terminal (Yink88564391 on X).
func codexOpensApp() bool {
	return settings.Shared().CodexOpen != "terminal" && codexAppInstalled()
}

// codexAppInstalled and codexAppOpener are the agent package's, vars so a
// test doesn't open a real app.
var (
	codexAppInstalled = agent.CodexAppInstalled
	codexAppOpener    = agent.OpenCodexApp
)

// agentLine is agentCommand with a's Launch already asked, for goos.
func agentLine(a *agent.Agent, launch, goos string) string {
	if a.WSL != "" {
		if goos != "windows" || !plainBin.MatchString(a.Bin) {
			return ""
		}
		if launch == "" {
			launch = a.Bin
		}
		ps := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		return "wsl.exe -d " + ps(a.WSL) + " -e sh -lc " + ps(`exec "${SHELL:-sh}" -lic `+shellQuote(launch))
	}
	if launch != "" {
		return launch
	}
	if bin := a.BinPath(); bin != "" {
		if goos == "windows" {
			return "& '" + strings.ReplaceAll(bin, "'", "''") + "'"
		}
		return shellQuote(bin)
	}
	return ""
}

// plainBin is a program name a distro's shell takes as it is.
var plainBin = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// RefusedSession is a session a delete left, and why.
type RefusedSession struct {
	ID     string `json:"id"`
	Error  string `json:"error"`
	Active bool   `json:"active"`
}

// DeletedSessions is what a delete did.
type DeletedSessions struct {
	Deleted []string         `json:"deleted"`
	Refused []RefusedSession `json:"refused"`
}

// deleteSessions moves the agent's sessions named to magpie's trash, one by
// one; one still being written is left, and said so. One seen only through
// the gateway has what magpie keeps of it moved there.
func deleteSessions(agentID string, ids []string) DeletedSessions {
	// the gateway sessions as listed: those with no native session
	native := sessions.NativeIDs(map[string]bool{agentID: true})[agentID]
	listed := map[string]usage.GatewaySession{}
	// every gateway session by its key, whose record a native
	// session's delete hides (sessions.DeleteSeen)
	seen := map[string]bool{}
	for _, g := range listedGateway(usage.GatewaySessions(time.Time{}, nil)) {
		seen[g.Agent+"|"+g.ID] = true
		if g.Agent == agentID && !native[g.ID] {
			listed[g.ID] = g
		}
	}
	out := DeletedSessions{Deleted: []string{}, Refused: []RefusedSession{}}
	for _, id := range ids {
		var err error
		if g, ok := listed[id]; ok {
			_, err = sessions.DeleteGateway(g.Agent, g.ID, g.ID, g.Last)
		} else if sessions.Forgettable(agentID) {
			// an uninstalled agent's rows of a database magpie only
			// reads: they leave the list, its files are not touched
			_, err = sessions.Forget(agentID, id)
		} else if !sessions.Deletable(agentID) {
			err = errors.New("magpie can't delete this agent's sessions")
		} else {
			_, err = sessions.DeleteSeen(agentID, id, func(key string) bool { return seen[key] })
		}
		if err != nil {
			out.Refused = append(out.Refused, RefusedSession{ID: id, Error: err.Error(), Active: errors.Is(err, sessions.ErrActive)})
			continue
		}
		out.Deleted = append(out.Deleted, id)
	}
	forgetStats()
	return out
}

func TrashAgentSessions(agentID string) DeletedSessions {
	var ids []string
	have := map[string]bool{}
	for _, m := range sessions.ListAgent(agentID) {
		if !have[m.ID] {
			have[m.ID] = true
			ids = append(ids, m.ID)
		}
	}
	native := sessions.NativeIDs(map[string]bool{agentID: true})[agentID]
	for _, g := range listedGateway(usage.GatewaySessions(time.Time{}, nil)) {
		if g.Agent == agentID && !native[g.ID] && !have[g.ID] {
			have[g.ID] = true
			ids = append(ids, g.ID)
		}
	}
	return deleteSessions(agentID, ids)
}

// listedGateway are the gateway sessions the session lists show: not those
// deleted here (sessions.DeleteGateway) and not used since.
func listedGateway(gs []usage.GatewaySession) []usage.GatewaySession {
	hidden := sessions.GatewayHidden()
	out := gs[:0:0]
	for _, g := range gs {
		if !hidden(g.Agent, g.ID, g.Last) {
			out = append(out, g)
		}
	}
	return out
}

// openTerminal runs a command in the chosen terminal.
func openTerminal(command, label, choice string) error {
	switch runtime.GOOS {
	case "windows":
		return openWinTerminal(command, choice)
	case "linux":
		return openLinuxTerminal(command, choice)
	}
	return openMacTerminal(command, label, choice)
}

// openMacTerminal runs a command in the chosen Mac terminal.
func openMacTerminal(command, label, choice string) error {
	var found terminalDiscovery
	if choice != terminalBundleID {
		var err error
		// the system default falls back to Terminal when nothing is found
		if found, err = discoverTerminals(); err != nil && choice != "" && choice != "system" {
			return err
		}
	}
	if choice == rexBundleID {
		for _, app := range found.Apps {
			if app.ID == rexBundleID {
				return openInRex(app.Path, command, label)
			}
		}
	}
	args, err := terminalOpenArgs(choice, found)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "magpie-resume-*.command")
	if err != nil {
		return err
	}
	script := "#!/bin/sh\n" + command + "\nexec \"${SHELL:-/bin/zsh}\" -l\n"
	_, err = f.WriteString(script)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o700)
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	args = append(args, f.Name())
	if err := proc.Command("open", args...).Run(); err != nil {
		os.Remove(f.Name())
		return err
	}
	// Terminal has read it long before
	time.AfterFunc(time.Minute, func() { os.Remove(f.Name()) })
	return nil
}

// agentTerminal is openTerminal, a var so a test opens no terminal.
var agentTerminal = openTerminal
