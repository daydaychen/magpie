package pii

import (
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/redact"
)

// A cache file read back holds what was written, and the spans with one
// label share that label's bytes: a full cache has some 180,000 spans
// and a handful of labels.
func TestCacheFileLabelsAreShared(t *testing.T) {
	c := newLRU(10)
	want := map[[32]byte][]redact.Found{}
	for i, text := range []string{"one", "two", "three"} {
		fs := []redact.Found{
			{Start: 0, End: 3 + i, Label: "private_url", Score: 0.5},
			{Start: 4, End: 9, Label: string([]byte("private_person")), Score: 1},
			{Start: 10, End: 12 + i, Label: string([]byte("private_url")), Score: 0.25},
		}
		want[sumOf(text)] = fs
		c.put(sumOf(text), fs)
	}
	c.put(sumOf("none"), nil)
	es, err := decodeCache(encodeCache(c))
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 4 {
		t.Fatalf("%d entries, want 4", len(es))
	}
	urls := map[*byte]bool{}
	for _, e := range es {
		if !reflect.DeepEqual(e.fs, want[e.k]) && !(len(e.fs) == 0 && want[e.k] == nil) {
			t.Fatalf("read back %v, want %v", e.fs, want[e.k])
		}
		for _, f := range e.fs {
			if f.Label == "private_url" {
				urls[unsafe.StringData(f.Label)] = true
			}
		}
	}
	if len(urls) != 1 {
		t.Fatalf("private_url is held %d times, want once", len(urls))
	}
}

func TestCacheJournalAppendReplayTruncateCompact(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "found-test.bin")
	prevCompact := cacheCompactBytes
	cacheCompactBytes = 1024
	t.Cleanup(func() { cacheCompactBytes = prevCompact })

	newBackend := func() *backend {
		return &backend{
			turn:    make(chan struct{}, 1),
			waiting: new(atomic.Int32),
			cache:   newLRU(64),
			disk:    new(diskState),
			path:    func() string { return path },
		}
	}

	bk := newBackend()
	k1 := sumOf("alpha")
	fs1 := []redact.Found{{Start: 0, End: 5, Label: "private_person", Score: 0.5}}
	bk.cache.mu.Lock()
	bk.cache.put(k1, fs1)
	bk.cache.mu.Unlock()
	bk.noteFound(k1, fs1)
	if err := bk.flushCache(); err != nil {
		t.Fatal(err)
	}
	fi1, err := os.Stat(path)
	if err != nil {
		t.Fatalf("initial snapshot missing: %v", err)
	}
	if _, err := os.Stat(cacheJournalPath(path)); !os.IsNotExist(err) {
		t.Fatalf("unexpected journal after initial snapshot: %v", err)
	}

	// Second flush appends to journal without rewriting the snapshot file.
	k2 := sumOf("beta")
	fs2 := []redact.Found{{Start: 1, End: 4, Label: "private_url", Score: 0.75}}
	bk.cache.mu.Lock()
	bk.cache.put(k2, fs2)
	bk.cache.mu.Unlock()
	bk.noteFound(k2, fs2)
	if err := bk.flushCache(); err != nil {
		t.Fatal(err)
	}
	fi2, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(fi1, fi2) {
		t.Fatalf("snapshot file was rewritten instead of appending to journal")
	}
	jInfo, err := os.Stat(cacheJournalPath(path))
	if err != nil || jInfo.Size() == 0 {
		t.Fatalf("expected non-empty journal, got size=%v err=%v", jInfo, err)
	}

	// Append garbage tail to simulate a crash mid-write; loadCache should truncate it
	// and keep both k1 (snapshot) and k2 (journal).
	f, err := os.OpenFile(cacheJournalPath(path), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte{0x05, 'b', 'a', 'd'})
	_ = f.Close()

	restarted := newBackend()
	restarted.loadCache()
	jInfoAfter, err := os.Stat(cacheJournalPath(path))
	if err != nil || jInfoAfter.Size() != jInfo.Size() {
		t.Fatalf("corrupt tail not truncated: got %v, want %d (err=%v)", jInfoAfter, jInfo.Size(), err)
	}
	restarted.cache.mu.Lock()
	got1, ok1 := restarted.cache.get(k1)
	got2, ok2 := restarted.cache.get(k2)
	restarted.cache.mu.Unlock()
	if !ok1 || !ok2 || !reflect.DeepEqual(got1, fs1) || !reflect.DeepEqual(got2, fs2) {
		t.Fatalf("reloaded entries mismatch: ok=(%v,%v) got1=%v got2=%v", ok1, ok2, got1, got2)
	}

	// Pushing journal over cacheCompactBytes triggers snapshot compaction and deletes journal.
	for i := range 25 {
		ki := sumOf(string(rune('a' + i)))
		fsi := []redact.Found{{Start: 0, End: 2, Label: "private_org", Score: 0.8}}
		restarted.cache.mu.Lock()
		restarted.cache.put(ki, fsi)
		restarted.cache.mu.Unlock()
		restarted.noteFound(ki, fsi)
	}
	if err := restarted.flushCache(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cacheJournalPath(path)); !os.IsNotExist(err) {
		t.Fatalf("journal should be removed after compaction: %v", err)
	}
	fi3, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(fi2, fi3) {
		t.Fatalf("snapshot should be replaced after compaction")
	}
}
