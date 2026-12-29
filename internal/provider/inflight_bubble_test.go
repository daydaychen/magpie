package provider

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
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
