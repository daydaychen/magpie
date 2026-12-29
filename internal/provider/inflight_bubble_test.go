package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// Work in flight that the whole process shares, begun inside a test's
// synctest bubble and waited on from outside it, as #8086's held build
// was: each of these made a channel when it began, and a caller outside
// the bubble waiting on it was a fatal error, "select on synctest
// channel from outside bubble", that took the test binary down (#8090).
// Each now goes through inFlight. outside runs once the bubble's work is
// under way (under), and release then lets that work end.
func acrossABubble(t *testing.T, under func() bool, inside, outside func(), release func()) {
	t.Helper()
	out := make(chan struct{})
	go func() {
		defer close(out)
		defer release()
		for deadline := time.Now().Add(10 * time.Second); !under(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				return
			}
		}
		outside()
	}()
	synctest.Test(t, func(t *testing.T) { inside() })
	select {
	case <-out:
	case <-time.After(30 * time.Second):
		t.Fatal("the caller outside the bubble never had its answer")
	}
}

// Codex's sign-in in the macOS keychain: one read at a time, which the
// others join. A reader outside the bubble whose read the bubble began is
// told magpie is waiting for the prompt, as any reader past keychainHold.
func TestCodexKeychainReadInABubbleWaitedOutside(t *testing.T) {
	home := signIn(t)
	k, account := codexInKeychain(t, home, "keyring")
	gate := make(chan struct{})
	k.gate = gate
	var outsideErr error
	acrossABubble(t, func() bool { finds, _ := k.counts(); return finds > 0 }, func() {
		if b, err := askCodexKeychain(account); err != nil || !strings.Contains(string(b), "agent_identity") {
			t.Errorf("the read in the bubble: %s %v", b, err)
		}
	}, func() {
		_, outsideErr = askCodexKeychain(account)
	}, func() { close(gate) })
	if !errors.Is(outsideErr, errKeychainWaiting) {
		t.Fatalf("the reader outside: %v; want told it waits for the prompt", outsideErr)
	}
	if finds, _ := k.counts(); finds != 1 {
		t.Fatalf("%d reads of the secret for one sign-in", finds)
	}
}

// `devin models list`: a caller with nothing known waits for the read
// under way, and one outside the bubble that began it takes what it read.
func TestDevinListInABubbleWaitedOutside(t *testing.T) {
	home := claudeHome(t)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	exe := filepath.Join(home, "devin")
	fakeDevin(t, exe)
	oldImages := devinImagesAt
	devinImagesAt = func(context.Context, string) map[string]bool { return nil }
	gate := filepath.Join(home, "gate")
	testenv.Program(t, exe, "#!/bin/sh\nwhile [ ! -e '"+gate+"' ]; do sleep 0.01; done\n"+
		`echo '{"families":[{"family_label":"SWE-2","family_uid":"swe-2","variants":[{"model_uid":"swe-2","label":"SWE-2"}]}]}'`+"\n")
	resetDevin := func() {
		for {
			devinFamiliesCache.Lock()
			busy := devinFamiliesCache.asking != nil
			if !busy {
				devinFamiliesCache.families, devinFamiliesCache.at = nil, time.Time{}
				devinFamiliesCache.failed, devinFamiliesCache.err = time.Time{}, nil
			}
			devinFamiliesCache.Unlock()
			if !busy {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	resetDevin()
	t.Cleanup(func() {
		os.WriteFile(gate, nil, 0o600)
		resetDevin()
		devinImagesAt = oldImages
	})
	// the caller outside waits in DevinFamilies' select, beside the
	// bubble's: the read ends only after both wait on it
	bothIn := func() bool {
		buf := make([]byte, 1<<20)
		n := 0
		for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
			head, _, _ := strings.Cut(g, "\n")
			if strings.Contains(head, "select") && strings.Contains(g, "provider.DevinFamilies(") {
				n++
			}
		}
		return n >= 2
	}
	var outside []DevinFamily
	var outsideErr error
	acrossABubble(t, func() bool {
		devinFamiliesCache.Lock()
		asking := devinFamiliesCache.asking != nil
		devinFamiliesCache.Unlock()
		return asking
	}, func() {
		if f, err := DevinFamilies(context.Background()); err != nil || len(f) != 1 {
			t.Errorf("the read in the bubble: %v %v", f, err)
		}
	}, func() {
		done := make(chan struct{})
		go func() {
			defer close(done)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			outside, outsideErr = DevinFamilies(ctx)
		}()
		for deadline := time.Now().Add(10 * time.Second); !bothIn() && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		os.WriteFile(gate, nil, 0o600)
		<-done
	}, func() { os.WriteFile(gate, nil, 0o600) })
	if outsideErr != nil || len(outside) != 1 || outside[0].UID != "swe-2" {
		t.Fatalf("the caller outside: %+v %v; want the bubble's read", outside, outsideErr)
	}
}

// isOver is false while the work goes on, and true from its end, though
// the channel ended gave may not be closed yet.
func TestInFlightIsOver(t *testing.T) {
	f := newInFlight()
	ended, stop := f.ended()
	defer stop()
	if f.isOver() {
		t.Fatal("over before it ended")
	}
	f.end()
	if !f.isOver() {
		t.Fatal("not over after it ended")
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("ended never closed")
	}
}
