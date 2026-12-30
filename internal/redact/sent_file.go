package redact

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/steady"
)

// What sentSpans remembers is kept on disk too, so a text sent before a
// restart goes on as it went after it. Held in memory only, an update
// masked every earlier turn of a conversation going on with what was known
// and found at its first request: a value a rule had found in a later
// turn's tool output went masked in the system prompt it had gone in as
// written, and a value known from another conversation went as written
// where it had gone masked. The prefix changed at its first message, and
// the conversation was written to the vendor's cache whole again on every
// account it was on (unscientific-9 on Discord: after updating magpie, the
// conversation resumed read only ~640 tokens from the cache).
//
// The file holds what the memo does, nothing of a value: a keyed hash of
// the route, what was covered and the text (keyed by redact.key, so no one
// can confirm a guessed text against it), and the places masked in it.

// sentSaveAfter is how long a change to what is remembered waits to be
// written, so that a turn's many texts are one write.
const sentSaveAfter = 5 * time.Second

// sentCompactBytes is how big the journal grows before the next flush
// folds it into the snapshot file: a few days at a few thousand requests
// a day. The journal is appended to (no rewrite, no fsync), so a flush
// costs one small write; only the rare compaction rewrites the whole
// file, instead of every five seconds as it did.
const sentCompactBytes = 4 << 20

// maxSentJournalBlock bounds a block length read from the journal.
const maxSentJournalBlock = 1 << 28

const sentMagic = "magpie-sent 1\n"

var sentFile struct {
	sync.Mutex // held after sentMemo's, when both are
	path       string
	loaded     bool // path's entries are in sentMemo
	dirty      bool // sentMemo has entries path hasn't
	timer      *time.Timer
	// pending are the entries added since the last flush, waiting to be
	// appended to the journal (or written in the snapshot when there is
	// none, or when the journal is due for compaction).
	pending map[[32]byte][]span
	// journalBytes is the journal's size on disk, to know when to compact.
	journalBytes int64
}

// sentJournalPath is where entries added since the last snapshot are
// appended: a sequence of length-prefixed blocks in sentMagic's format.
func sentJournalPath(path string) string { return path + ".journal" }

// SetSentPath chooses where what was sent is remembered across restarts;
// "" keeps it in memory only. The gateway's owner sets it, beside
// SetKeyPath, before requests arrive.
func SetSentPath(path string) {
	sentFile.Lock()
	defer sentFile.Unlock()
	if sentFile.path != path {
		sentFile.path, sentFile.loaded = path, false
		sentFile.dirty = false
		sentFile.pending = nil
		sentFile.journalBytes = 0
	}
}

// loadSent brings what the files remember into sentMemo, once for its
// path. It is called with sentMemo held. What is remembered in memory
// already wins over the files: it is newer. A snapshot that can't be read
// whole is not read at all: what it held is unknown, and the texts are
// masked as they were before the file was kept; the journal is replayed
// regardless, as each block stands on its own.
func loadSent() {
	sentFile.Lock()
	path, loaded := sentFile.path, sentFile.loaded
	sentFile.loaded = true
	sentFile.Unlock()
	if loaded || path == "" {
		return
	}
	// the older generation: what is used again moves to the newer one
	// (sentSpans), and what isn't goes at the next turnover
	if sentMemo.old == nil {
		sentMemo.old = map[[32]byte][]span{}
	}
	if sentMemo.cur == nil {
		// a nil newer generation is a turnover at the next sentAdd, which
		// would let go of what was just read
		sentMemo.cur = map[[32]byte][]span{}
	}
	if b, err := os.ReadFile(path); err == nil {
		if m, err := decodeSent(b); err == nil {
			for k, sp := range m {
				if _, ok := sentMemo.cur[k]; ok {
					continue
				}
				if _, ok := sentMemo.old[k]; !ok {
					sentMemo.old[k] = sp
				}
			}
		}
	}
	journal := sentJournalPath(path)
	journalBytes := readSentJournal(journal, func(m map[[32]byte][]span) {
		for k, sp := range m {
			sentAdd(k, sp)
		}
	})
	sentFile.Lock()
	if sentFile.path == path {
		sentFile.journalBytes = journalBytes
	}
	sentFile.Unlock()
}

// readSentJournal replays each whole block of the journal through merge,
// and gives how many bytes of it are whole. A tail a crash cut off part
// way is dropped (truncated) so later appends stay readable; a block that
// doesn't parse stops the replay there, as what follows can't be trusted.
func readSentJournal(path string, merge func(map[[32]byte][]span)) int64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pos := 0
	for pos < len(b) {
		n, w := binary.Uvarint(b[pos:])
		if w <= 0 || n == 0 || n > maxSentJournalBlock {
			break
		}
		// Only a whole block moves pos: a cut tail is dropped entirely,
		// header and all, so the next append starts on a record boundary.
		start := pos + w
		if n > uint64(len(b)-start) {
			break
		}
		m, err := decodeSent(b[start : start+int(n)])
		if err != nil {
			break
		}
		merge(m)
		pos = start + int(n)
	}
	if pos < len(b) {
		_ = os.Truncate(path, int64(pos))
	}
	return int64(pos)
}

// sentChanged says sentMemo has a new entry the file hasn't, and keeps
// it for the next flush; called with sentMemo held. The write comes
// sentSaveAfter later, off the request.
func sentChanged(k [32]byte, sp []span) {
	sentFile.Lock()
	defer sentFile.Unlock()
	if sentFile.path == "" {
		return
	}
	if sentFile.pending == nil {
		sentFile.pending = map[[32]byte][]span{}
	}
	sentFile.pending[k] = sp
	sentFile.dirty = true
	if sentFile.timer == nil {
		sentFile.timer = time.AfterFunc(sentSaveAfter, func() { FlushSent() })
	}
}

// FlushSent writes what is remembered of the texts sent, if anything
// changed since the last write: the gateway calls it as it ends, for the
// next start. New entries are appended to the journal; only when there
// is no snapshot yet, or the journal has grown past sentCompactBytes, is
// the snapshot rewritten whole.
func FlushSent() {
	sentSaving.Lock()
	defer sentSaving.Unlock()
	sentFile.Lock()
	if sentFile.timer != nil {
		sentFile.timer.Stop()
		sentFile.timer = nil
	}
	path, dirty := sentFile.path, sentFile.dirty
	pending := sentFile.pending
	sentFile.pending = nil
	sentFile.dirty = false
	journalBytes := sentFile.journalBytes
	sentFile.Unlock()
	if path == "" || !dirty || len(pending) == 0 {
		return
	}
	block := encodeSent(pending)
	if _, err := os.Stat(path); err != nil || journalBytes+int64(len(block)) >= sentCompactBytes {
		if err := writeSentSnapshot(path); err != nil {
			restoreSentPending(path, pending)
		}
		return
	}
	if err := appendSentJournal(sentJournalPath(path), block); err != nil {
		restoreSentPending(path, pending)
		return
	}
	sentFile.Lock()
	if sentFile.path == path {
		sentFile.journalBytes = journalBytes + int64(len(block))
	}
	sentFile.Unlock()
}

// restoreSentPending puts back entries a failed flush didn't write, to be
// tried again at the next change or end.
func restoreSentPending(path string, pending map[[32]byte][]span) {
	sentFile.Lock()
	defer sentFile.Unlock()
	if sentFile.path != path {
		return
	}
	if sentFile.pending == nil {
		sentFile.pending = map[[32]byte][]span{}
	}
	for k, sp := range pending {
		if _, ok := sentFile.pending[k]; !ok {
			sentFile.pending[k] = sp
		}
	}
	sentFile.dirty = true
}

// writeSentSnapshot writes everything remembered as the snapshot file,
// then drops the journal it folds in. The snapshot is flushed to the disk
// before it is renamed in, as it was when it was written every time.
func writeSentSnapshot(path string) error {
	sentMemo.Lock()
	all := make(map[[32]byte][]span, len(sentMemo.cur)+len(sentMemo.old))
	for k, sp := range sentMemo.old {
		all[k] = sp
	}
	for k, sp := range sentMemo.cur {
		all[k] = sp
	}
	sentMemo.Unlock()
	if err := writeSent(path, encodeSent(all)); err != nil {
		return err
	}
	os.Remove(sentJournalPath(path))
	sentFile.Lock()
	if sentFile.path == path {
		sentFile.journalBytes = 0
	}
	sentFile.Unlock()
	return nil
}

// appendSentJournal appends one block to the journal in a single write,
// without flushing it to the disk: what is lost in a crash is a block the
// next flush writes again, never data.
func appendSentJournal(path string, block []byte) error {
	rec := binary.AppendUvarint(nil, uint64(len(block)))
	rec = append(rec, block...)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(rec)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// sentSaving keeps two writes of the file from crossing.
var sentSaving sync.Mutex

// writeSent writes b to path through a temp file renamed over it, so a
// reader never sees half of it. The folder is not made: it is magpie's,
// made with the key before anything is masked, and one gone since (a
// test's, removed as it ended) is not made again by a write after it.
func writeSent(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = steady.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func encodeSent(m map[[32]byte][]span) []byte {
	var b bytes.Buffer
	b.WriteString(sentMagic)
	b.Write(binary.AppendUvarint(nil, uint64(len(m))))
	str := func(s string) {
		b.Write(binary.AppendUvarint(nil, uint64(len(s))))
		b.WriteString(s)
	}
	for k, sp := range m {
		b.Write(k[:])
		b.Write(binary.AppendUvarint(nil, uint64(len(sp))))
		for _, s := range sp {
			b.Write(binary.AppendUvarint(nil, uint64(s.start)))
			b.Write(binary.AppendUvarint(nil, uint64(s.end)))
			str(s.kind)
			str(s.by)
			b.Write(binary.LittleEndian.AppendUint64(nil, math.Float64bits(s.score)))
			if s.bare {
				b.WriteByte(1)
			} else {
				b.WriteByte(0)
			}
		}
	}
	return b.Bytes()
}

var errSentFile = errors.New("redact: not a file of texts sent")

// maxSentField bounds a length read from the file: no span's place, kind
// or finder's name is near it.
const maxSentField = 1 << 30

func decodeSent(b []byte) (map[[32]byte][]span, error) {
	if !bytes.HasPrefix(b, []byte(sentMagic)) {
		return nil, errSentFile
	}
	r := bufio.NewReader(bytes.NewReader(b[len(sentMagic):]))
	num := func() (int, error) {
		n, err := binary.ReadUvarint(r)
		if err != nil {
			return 0, err
		}
		if n > maxSentField {
			return 0, errSentFile
		}
		return int(n), nil
	}
	str := func() (string, error) {
		n, err := num()
		if err != nil {
			return "", err
		}
		if n > len(b) {
			return "", errSentFile
		}
		s := make([]byte, n)
		if _, err := io.ReadFull(r, s); err != nil {
			return "", err
		}
		return string(s), nil
	}
	n, err := num()
	if err != nil {
		return nil, err
	}
	if n > 2*sentEntries {
		return nil, errSentFile
	}
	m := make(map[[32]byte][]span, n)
	for range n {
		var k [32]byte
		if _, err := io.ReadFull(r, k[:]); err != nil {
			return nil, err
		}
		c, err := num()
		if err != nil {
			return nil, err
		}
		if c > len(b) {
			return nil, errSentFile
		}
		sp := make([]span, 0, c)
		for range c {
			var s span
			if s.start, err = num(); err != nil {
				return nil, err
			}
			if s.end, err = num(); err != nil {
				return nil, err
			}
			if s.end < s.start {
				return nil, errSentFile
			}
			if s.kind, err = str(); err != nil {
				return nil, err
			}
			if s.by, err = str(); err != nil {
				return nil, err
			}
			var f [9]byte
			if _, err := io.ReadFull(r, f[:]); err != nil {
				return nil, err
			}
			s.score = math.Float64frombits(binary.LittleEndian.Uint64(f[:8]))
			s.bare = f[8] == 1
			sp = append(sp, s)
		}
		m[k] = sp
	}
	if _, err := r.ReadByte(); err != io.EOF {
		return nil, errSentFile // more than it says: not whole
	}
	return m, nil
}
