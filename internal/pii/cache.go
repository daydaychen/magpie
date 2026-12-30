package pii

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/redact"
)

// What Find learned is kept on disk too, so that a restart doesn't ask the
// model about every history again: after one, each request's whole
// history was a miss, and on a CPU the requests queued for minutes behind
// each other (#3682). The file holds a text's sha256, and where in it the
// model found what, with the label: never the text. It is named for the
// model it came from, so another model's answers are never read as this
// one's, and lives with the model, in magpie's cache (Remove deletes it).

// cacheMagic starts the file; a file that doesn't start with it (or
// cacheMagic1), or ends part way, is read as empty.
const cacheMagic = "pfound02"

// cacheMagic1 starts a file written before a span kept its score, and
// only what was over the model's default threshold. Its spans are read
// as sure (score 1), masked at any threshold as they were before; a
// text not in it is asked about with its scores.
const cacheMagic1 = "pfound01"

func cachePath() string { return filepath.Join(dir(), "found-"+modelSHA[:12]+".bin") }

// saveAfter is how long after an answer changes are flushed: one write
// for a burst of requests.
var saveAfter = 5 * time.Second

// cacheCompactBytes is how big the journal grows before the next flush
// folds it into the snapshot file.
var cacheCompactBytes int64 = 4 << 20

const maxCacheJournalBlock = 1 << 28

func cacheJournalPath(p string) string { return p + ".journal" }

// diskState is a backend's cache file: read once, written saveAfter
// after an answer.
type diskState struct {
	mu           sync.Mutex
	loaded       string // the file read into cache, once
	timer        *time.Timer
	pending      map[[32]byte][]redact.Found
	journalBytes int64
	saving       sync.Mutex
	// saves counts a timer's write from when it is set until it is
	// done, so a test's cleanup can wait for one under way.
	saves sync.WaitGroup
}

var disk diskState

// loadCache reads the snapshot and journal into cache, the first time Find is asked.
func (bk *backend) loadCache() {
	disk, cache := bk.disk, bk.cache
	disk.mu.Lock()
	defer disk.mu.Unlock()
	p := bk.path()
	if disk.loaded == p {
		return
	}
	disk.loaded = p
	var snap []entry
	if b, err := os.ReadFile(p); err == nil {
		if es, err := decodeCache(b); err == nil {
			snap = es
		}
	}
	var journalEntries []entry
	journalBytes := readCacheJournal(cacheJournalPath(p), func(es []entry) {
		journalEntries = append(journalEntries, es...)
	})
	disk.journalBytes = journalBytes
	if len(snap) == 0 && len(journalEntries) == 0 {
		return
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	preExisting := make(map[[32]byte]bool, len(cache.m))
	for k := range cache.m {
		preExisting[k] = true
	}
	for _, e := range snap {
		if !preExisting[e.k] {
			cache.put(e.k, e.fs)
		}
	}
	for _, e := range journalEntries {
		if !preExisting[e.k] {
			cache.put(e.k, e.fs)
		}
	}
}

// noteFound records a newly found entry to be flushed to the cache journal.
func (bk *backend) noteFound(k [32]byte, fs []redact.Found) {
	disk := bk.disk
	disk.mu.Lock()
	if disk.pending == nil {
		disk.pending = map[[32]byte][]redact.Found{}
	}
	disk.pending[k] = fs
	disk.mu.Unlock()
}

// stopTimerLocked cancels a pending flush timer under d.mu and balances
// the saves WaitGroup when the timer had not fired yet.
func (d *diskState) stopTimerLocked() {
	if d.timer != nil {
		if d.timer.Stop() {
			d.saves.Done()
		}
		d.timer = nil
	}
}

// saveSoon flushes pending entries saveAfter from now, unless a flush is due.
func (bk *backend) saveSoon() {
	disk := bk.disk
	disk.mu.Lock()
	defer disk.mu.Unlock()
	if disk.timer == nil {
		disk.saves.Add(1)
		disk.timer = time.AfterFunc(saveAfter, func() {
			defer disk.saves.Done()
			disk.mu.Lock()
			disk.timer = nil
			disk.mu.Unlock()
			_ = bk.flushCache()
		})
	}
}

// FlushCache flushes pending privacy cache entries for all local backends.
func FlushCache() {
	_ = pf.flushCache()
	_ = guardBackend.flushCache()
}

func (bk *backend) flushCache() error {
	disk := bk.disk
	disk.saving.Lock()
	defer disk.saving.Unlock()
	disk.mu.Lock()
	disk.stopTimerLocked()
	pending := disk.pending
	disk.pending = nil
	journalBytes := disk.journalBytes
	disk.mu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	p := bk.path()
	es := make([]entry, 0, len(pending))
	for k, fs := range pending {
		es = append(es, entry{k: k, fs: fs})
	}
	block := encodeCacheEntries(es)
	var lenBuf [binary.MaxVarintLen64]byte
	w := binary.PutUvarint(lenBuf[:], uint64(len(block)))
	frameLen := int64(w + len(block))
	if _, err := os.Stat(p); err != nil || journalBytes+frameLen >= cacheCompactBytes {
		if err := bk.writeSnapshotLocked(p); err != nil {
			bk.restorePending(pending)
			return err
		}
		return nil
	}
	if err := appendCacheJournal(cacheJournalPath(p), lenBuf[:w], block); err != nil {
		bk.restorePending(pending)
		return err
	}
	disk.mu.Lock()
	disk.journalBytes = journalBytes + frameLen
	disk.mu.Unlock()
	return nil
}

func (bk *backend) restorePending(pending map[[32]byte][]redact.Found) {
	disk := bk.disk
	disk.mu.Lock()
	if disk.pending == nil {
		disk.pending = map[[32]byte][]redact.Found{}
	}
	for k, fs := range pending {
		if _, ok := disk.pending[k]; !ok {
			disk.pending[k] = fs
		}
	}
	disk.mu.Unlock()
}

func appendCacheJournal(path string, lenPrefix, block []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	buf := make([]byte, len(lenPrefix)+len(block))
	copy(buf, lenPrefix)
	copy(buf[len(lenPrefix):], block)
	_, err = f.Write(buf)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func readCacheJournal(path string, merge func([]entry)) int64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pos := 0
	for pos < len(b) {
		n, w := binary.Uvarint(b[pos:])
		if w <= 0 || n == 0 || n > maxCacheJournalBlock {
			break
		}
		start := pos + w
		if n > uint64(len(b)-start) {
			break
		}
		es, err := decodeCache(b[start : start+int(n)])
		if err != nil {
			break
		}
		merge(es)
		pos = start + int(n)
	}
	if pos < len(b) {
		_ = os.Truncate(path, int64(pos))
	}
	return int64(pos)
}

// saveCache writes what cache holds, oldest first, to a file beside the
// old one and renames it over it: a reader never sees half of it.
func saveCache() error { return pf.saveCache() }

func (bk *backend) saveCache() error {
	disk := bk.disk
	disk.saving.Lock()
	defer disk.saving.Unlock()
	disk.mu.Lock()
	disk.stopTimerLocked()
	disk.pending = nil
	disk.mu.Unlock()
	return bk.writeSnapshotLocked(bk.path())
}

func (bk *backend) writeSnapshotLocked(p string) error {
	cache := bk.cache
	cache.mu.Lock()
	b := encodeCache(cache)
	cache.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), "found-*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	_ = os.Remove(cacheJournalPath(p))
	bk.disk.mu.Lock()
	bk.disk.journalBytes = 0
	bk.disk.mu.Unlock()
	return nil
}

// encodeCache is c, oldest first: the magic, a count, then each entry's
// hash, its spans' count and each span's start, end, score (a float32)
// and label.
func encodeCache(c *lru) []byte {
	es := make([]entry, 0, c.ll.Len())
	for e := c.ll.Back(); e != nil; e = e.Prev() {
		es = append(es, *e.Value.(*entry))
	}
	return encodeCacheEntries(es)
}

func encodeCacheEntries(es []entry) []byte {
	size := len(cacheMagic) + 4
	for _, en := range es {
		size += 34
		for _, f := range en.fs {
			size += 13 + min(len(f.Label), 255)
		}
	}
	b := make([]byte, 0, size)
	b = append(b, cacheMagic...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(es)))
	for _, en := range es {
		b = append(b, en.k[:]...)
		b = binary.LittleEndian.AppendUint16(b, uint16(len(en.fs)))
		for _, f := range en.fs {
			label := f.Label
			if len(label) > 255 {
				label = label[:255]
			}
			b = binary.LittleEndian.AppendUint32(b, uint32(f.Start))
			b = binary.LittleEndian.AppendUint32(b, uint32(f.End))
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(f.Score)))
			b = append(b, byte(len(label)))
			b = append(b, label...)
		}
	}
	return b
}

var errBadCache = errors.New("not a cache file")

// decodeCache reads what encodeCache wrote. The file holds a label for
// every span, from a handful of names: each name is made once, and every
// span with it shares it.
func decodeCache(b []byte) ([]entry, error) {
	scored := bytes.HasPrefix(b, []byte(cacheMagic))
	if !scored && !bytes.HasPrefix(b, []byte(cacheMagic1)) {
		return nil, errBadCache
	}
	p := b[len(cacheMagic):]
	if len(p) < 4 {
		return nil, io.ErrUnexpectedEOF
	}
	n := binary.LittleEndian.Uint32(p)
	p = p[4:]
	if n > uint32(len(b)/34) { // each entry is 34 bytes at least
		return nil, errBadCache
	}
	head := 8 // a span's start and end, then its score if scored
	if scored {
		head = 12
	}
	labels := map[string]string{}
	out := make([]entry, 0, n)
	for i := uint32(0); i < n; i++ {
		if len(p) < 34 {
			return nil, io.ErrUnexpectedEOF
		}
		var e entry
		copy(e.k[:], p)
		spans := int(binary.LittleEndian.Uint16(p[32:]))
		p = p[34:]
		if spans > len(p)/(head+1) {
			return nil, io.ErrUnexpectedEOF
		}
		if spans > 0 {
			e.fs = make([]redact.Found, 0, spans)
		}
		for j := 0; j < spans; j++ {
			if len(p) < head+1 {
				return nil, io.ErrUnexpectedEOF
			}
			start, end := binary.LittleEndian.Uint32(p), binary.LittleEndian.Uint32(p[4:])
			score := float32(1)
			if scored {
				score = math.Float32frombits(binary.LittleEndian.Uint32(p[8:]))
				if !(score >= 0 && score <= 1) {
					return nil, errBadCache
				}
			}
			l := int(p[head])
			p = p[head+1:]
			if len(p) < l {
				return nil, io.ErrUnexpectedEOF
			}
			name := p[:l]
			p = p[l:]
			if start >= end {
				return nil, errBadCache
			}
			label, ok := labels[string(name)]
			if !ok {
				label = string(name)
				labels[label] = label
			}
			e.fs = append(e.fs, redact.Found{Start: int(start), End: int(end), Label: label, Score: float64(score)})
		}
		out = append(out, e)
	}
	if len(p) > 0 {
		return nil, errBadCache // more than it said
	}
	return out, nil
}
