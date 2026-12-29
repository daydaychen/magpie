package sessions

import (
	"os"
	"testing"
)

// An agent uninstalled with its folders deleted leaves nothing in the
// listing, kept or cached (_SekiBetu_ on X).
func TestGoneAgentLeavesNoSession(t *testing.T) {
	claude, codex := setup(t)
	const cc, cx = "claude:11111111-2222-3333-4444-555555555555", "codex:01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"
	first := List(All)
	keptRow(t, first, cc)
	keptRow(t, first, cx)
	if err := os.RemoveAll(claude); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(codex); err != nil {
		t.Fatal(err)
	}
	for _, s := range List(All) {
		t.Errorf("still listed after its files were deleted: %s:%s", s.Agent, s.ID)
	}
	mu.Lock()
	n := len(cache)
	mu.Unlock()
	if n != 0 {
		t.Errorf("%d parses kept of files that are gone", n)
	}
}
