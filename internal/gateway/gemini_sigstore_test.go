package gateway

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSignatureTouchDebounced(t *testing.T) {
	dir := t.TempDir()
	prevDir := sigDir
	sigDir = func() string { return dir }
	t.Cleanup(func() { sigDir = prevDir })

	const sig = "thought-sig-example"
	const by = "gemini"

	key := keepSignature(sig)
	if key == "" {
		t.Fatal("keepSignature returned empty key")
	}
	noteSigner(sig, by)

	sigPath := filepath.Join(dir, key)
	signerPath := filepath.Join(dir, key+signerExt)

	recent := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, p := range []string{sigPath, signerPath} {
		if err := os.Chtimes(p, recent, recent); err != nil {
			t.Fatal(err)
		}
	}

	// Within sigTouchAfter, hits should not update mtime.
	if got := keepSignature(sig); got != key {
		t.Fatalf("keepSignature=%q, want %q", got, key)
	}
	if got := keptSignature(key); got != sig {
		t.Fatalf("keptSignature=%q, want %q", got, sig)
	}
	noteSigner(sig, by)
	if got := signerOf(sig); got != by {
		t.Fatalf("signerOf=%q, want %q", got, by)
	}
	for _, p := range []string{sigPath, signerPath} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(recent) {
			t.Fatalf("%s mtime updated within 24h: got %v, want %v", filepath.Base(p), fi.ModTime(), recent)
		}
	}

	// Older than sigTouchAfter, hits refresh mtime.
	stale := time.Now().Add(-25 * time.Hour).Truncate(time.Second)
	for _, p := range []string{sigPath, signerPath} {
		if err := os.Chtimes(p, stale, stale); err != nil {
			t.Fatal(err)
		}
	}
	if got := keptSignature(key); got != sig {
		t.Fatalf("keptSignature=%q, want %q", got, sig)
	}
	if got := signerOf(sig); got != by {
		t.Fatalf("signerOf=%q, want %q", got, by)
	}
	for _, p := range []string{sigPath, signerPath} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if time.Since(fi.ModTime()) > time.Minute {
			t.Fatalf("%s mtime not refreshed after >24h: got %v", filepath.Base(p), fi.ModTime())
		}
	}
}
