package usage

// The ledger keeps every call forever; at a few thousand calls a day it
// grows to hundreds of MB a year. Records older than usageHotDays are
// moved from usage.jsonl into gzipped files a month under usage-archive,
// and the readers that need old calls read them beside the ledger: the log
// index prepends their blocks (so the Usage, Routing and Sessions pages,
// Visit and the budget and key-spend sums see every call as before), Load
// reads them, and the reported-request and plugin marks look in them when
// the ledger no longer has them.
//
// usage.jsonl keeps only the recent days, so the file every request
// appends to stays small; the archive files are compressed and never
// rewritten, only appended to when another rotation folds more of a month
// in.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// usageHotDays is how many days the ledger keeps in usage.jsonl; older
// records go to the monthly archive files.
var usageHotDays = 7

// usageRotateBytes is how big the ledger must be before a rotation is
// looked at, and usageRotateEvery how often it is looked at.
var (
	usageRotateBytes = int64(1 << 20)
	usageRotateEvery = 6 * time.Hour
)

var rotateChecked atomic.Int64

// ArchiveDir is where the ledger's older days are kept: a gzipped file a
// month, named YYYY-MM.jsonl.gz.
func ArchiveDir() string { return filepath.Join(filepath.Dir(Path()), "usage-archive") }

func archiveFile(month string) string { return filepath.Join(ArchiveDir(), month+".jsonl.gz") }

// archiveFiles lists the archive files, oldest first.
func archiveFiles() []string {
	es, err := os.ReadDir(ArchiveDir())
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range es {
		name := e.Name()
		if !strings.HasSuffix(name, ".jsonl.gz") {
			continue
		}
		out = append(out, filepath.Join(ArchiveDir(), name))
	}
	sort.Strings(out)
	return out
}

// ledgerSources are the archive files and the ledger, oldest first.
func ledgerSources() []string {
	return append(archiveFiles(), Path())
}

// archiveSignature names the archive files as they are, for a reader that
// keeps what it parsed of them: each name, size and time.
func archiveSignature() string {
	var b strings.Builder
	for _, p := range archiveFiles() {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", filepath.Base(p), fi.Size(), fi.ModTime().UnixNano())
	}
	return b.String()
}

// openLedgerFile opens a ledger or archive file, decompressing a .gz.
func openLedgerFile(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(path, ".gz") {
		return f, nil
	}
	z, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &gzipCloser{Reader: z, closers: []io.Closer{z, f}}, nil
}

type gzipCloser struct {
	io.Reader
	closers []io.Closer
}

func (r *gzipCloser) Close() error {
	var err error
	for _, c := range r.closers {
		if cerr := c.Close(); err == nil {
			err = cerr
		}
	}
	return err
}

// rotateLedger moves records older than usageHotDays from usage.jsonl into
// the monthly archive files. Tests call it directly; Append calls it when
// due.
func rotateLedger(now time.Time) {
	mu.Lock()
	defer mu.Unlock()
	rotateLedgerLocked(now)
}

// rotateLedgerLocked is rotateLedger with mu held.
func rotateLedgerLocked(now time.Time) {
	path := Path()
	f, err := os.Open(path)
	if err != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -usageHotDays)
	dir := filepath.Dir(path)
	hot, err := os.CreateTemp(dir, ".usage.jsonl.*")
	if err != nil {
		f.Close()
		return
	}
	months := map[string]*os.File{}
	cleanup := func() {
		f.Close()
		hot.Close()
		os.Remove(hot.Name())
		for _, mf := range months {
			mf.Close()
			os.Remove(mf.Name())
		}
	}
	moved := false
	rd := bufio.NewReaderSize(f, 1<<20)
	for {
		line, rerr := rd.ReadBytes('\n')
		if len(line) > 0 {
			var head struct {
				T time.Time `json:"t"`
			}
			json.Unmarshal(line, &head)
			if !head.T.IsZero() && head.T.Before(cutoff) {
				month := head.T.UTC().Format("2006-01")
				mf := months[month]
				if mf == nil {
					mf, err = os.CreateTemp(dir, ".usage-archive-*")
					if err != nil {
						cleanup()
						return
					}
					months[month] = mf
				}
				if _, err := mf.Write(line); err != nil {
					cleanup()
					return
				}
				moved = true
			} else if _, err := hot.Write(line); err != nil {
				cleanup()
				return
			}
		}
		if rerr != nil {
			break
		}
	}
	if !moved {
		cleanup()
		return
	}
	f.Close()
	_ = os.MkdirAll(ArchiveDir(), 0o755)
	for month, mf := range months {
		if err := mf.Close(); err != nil {
			cleanup()
			return
		}
		if err := appendArchiveMonth(month, mf.Name()); err != nil {
			cleanup()
			return
		}
		os.Remove(mf.Name())
	}
	// the held handle is of the file being replaced: the next append opens the new one
	if heldLog.f != nil {
		heldLog.f.Close()
		heldLog.f = nil
	}
	hot.Chmod(0o600)
	if err := hot.Close(); err != nil {
		os.Remove(hot.Name())
		return
	}
	if err := os.Rename(hot.Name(), path); err != nil {
		os.Remove(hot.Name())
	}
}

// appendArchiveMonth folds plainPath's lines into month's archive as
// another gzip member, replacing the archive through a temp file so a
// crash leaves either the old archive or the new one whole.
func appendArchiveMonth(month, plainPath string) error {
	dst := archiveFile(month)
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".usage-archive-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if old, err := os.Open(dst); err == nil {
		_, err = io.Copy(tmp, old)
		old.Close()
		if err != nil {
			tmp.Close()
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		tmp.Close()
		return err
	}
	src, err := os.Open(plainPath)
	if err != nil {
		tmp.Close()
		return err
	}
	zw := gzip.NewWriter(tmp)
	if _, err := io.Copy(zw, src); err != nil {
		src.Close()
		zw.Close()
		tmp.Close()
		return err
	}
	src.Close()
	if err := zw.Close(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// maybeRotateLedger looks at whether old records are due to move to the
// archive, at most once every usageRotateEvery. Called from Append with mu
// held.
func maybeRotateLedgerLocked(now time.Time) {
	if testing.Testing() {
		return
	}
	last := rotateChecked.Load()
	if last != 0 && now.UnixNano()-last < int64(usageRotateEvery) {
		return
	}
	if fi, err := os.Stat(Path()); err != nil || fi.Size() < usageRotateBytes {
		return
	}
	rotateChecked.Store(now.UnixNano())
	rotateLedgerLocked(now)
}

// archivedRecordLine reports whether line is a reported call's line and
// its rid, as catchUpReported reads it.
func archivedReportedRID(line []byte) (string, bool) {
	if !bytes.Contains(line, reportedMark) {
		return "", false
	}
	var r struct {
		RID    string `json:"rid"`
		Source string `json:"source"`
	}
	if json.Unmarshal(line, &r) != nil || r.Source != SourceReported || r.RID == "" {
		return "", false
	}
	return r.RID, true
}

// scanArchivedReported adds the reported calls the archive files hold to
// reported.rids.
func scanArchivedReported() {
	for _, p := range archiveFiles() {
		rc, err := openLedgerFile(p)
		if err != nil {
			continue
		}
		rd := bufio.NewReaderSize(rc, 64<<10)
		for {
			line, rerr := rd.ReadBytes('\n')
			if len(line) > 0 {
				if rid, ok := archivedReportedRID(line); ok {
					reported.rids[rid] = true
				}
			}
			if rerr != nil {
				break
			}
		}
		rc.Close()
	}
}

// archiveBlocks is an archive file's parsed blocks, kept for its size and
// time: archives are never rewritten, so what was parsed stands.
type archiveParsed struct {
	stamp           string
	blocks, probes  []*rowChunk
	first, firstOwn time.Time
	keyProviders    map[string]bool
	hosts           map[string]string
}

var archiveCache struct {
	sync.Mutex
	byPath map[string]*archiveParsed
	// combined is the merge of every archive as of sig
	sig string
	all *archiveParsed
}

// archivesSnapshot gives the archive signature and the blocks of every
// archive file, oldest first.
func archivesSnapshot() (string, *archiveParsed) {
	sig := archiveSignature()
	if sig == "" {
		return "", nil
	}
	archiveCache.Lock()
	if archiveCache.all != nil && archiveCache.sig == sig {
		all := archiveCache.all
		archiveCache.Unlock()
		return sig, all
	}
	archiveCache.Unlock()
	files := archiveFiles()
	parsed := make([]*archiveParsed, 0, len(files))
	for _, p := range files {
		if e := loadArchive(p); e != nil {
			parsed = append(parsed, e)
		}
	}
	all := &archiveParsed{stamp: sig, keyProviders: map[string]bool{}, hosts: map[string]string{}}
	for _, e := range parsed {
		all.blocks = append(all.blocks, e.blocks...)
		all.probes = append(all.probes, e.probes...)
		if all.first.IsZero() || !e.first.IsZero() && e.first.Before(all.first) {
			all.first = e.first
		}
		if all.firstOwn.IsZero() || !e.firstOwn.IsZero() && e.firstOwn.Before(all.firstOwn) {
			all.firstOwn = e.firstOwn
		}
		for k := range e.keyProviders {
			all.keyProviders[k] = true
		}
		for k, v := range e.hosts {
			if to, ok := all.hosts[k]; !ok {
				all.hosts[k] = v
			} else if to != v {
				all.hosts[k] = ""
			}
		}
	}
	archiveCache.Lock()
	archiveCache.sig, archiveCache.all = sig, all
	archiveCache.Unlock()
	return sig, all
}

func loadArchive(path string) *archiveParsed {
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	stamp := fmt.Sprintf("%d:%d", fi.Size(), fi.ModTime().UnixNano())
	archiveCache.Lock()
	if e := archiveCache.byPath[path]; e != nil && e.stamp == stamp {
		archiveCache.Unlock()
		return e
	}
	archiveCache.Unlock()
	e := parseArchive(path, stamp)
	archiveCache.Lock()
	if archiveCache.byPath == nil {
		archiveCache.byPath = map[string]*archiveParsed{}
	}
	archiveCache.byPath[path] = e
	archiveCache.Unlock()
	return e
}

// parseArchive reads an archive file into blocks as the log index reads
// usage.jsonl, so what a reader asks of the ledger works the same on the
// archived days.
func parseArchive(path, stamp string) *archiveParsed {
	rc, err := openLedgerFile(path)
	if err != nil {
		return nil
	}
	defer rc.Close()
	e := &archiveParsed{stamp: stamp, keyProviders: map[string]bool{}, hosts: map[string]string{}}
	snap := &logSnapshot{keyProviders: e.keyProviders, hosts: e.hosts}
	var tail *rowChunk
	probes := probeRows{}
	routes := routeRows{}
	rd := bufio.NewReaderSize(rc, 1<<20)
	var off int64
	var long []byte
	for {
		b, kept, rerr := readLine(rd, long)
		long = kept
		if rerr != nil && len(b) == 0 {
			break
		}
		off += int64(len(b))
		var r Record
		if json.Unmarshal(b, &r) == nil {
			snap.sawHost(r)
			if r.IsProbe() {
				if !quietProbe(r) {
					probes.add(r, off)
				}
			} else {
				if tail == nil {
					tail = &rowChunk{}
				}
				routes.handedOn(tail, &r)
				tail.add(Row{Record: r, Source: r.Source}, "", off, false)
				routes.seen(tail, len(tail.Rows)-1)
				if !r.IsRejected() && (e.first.IsZero() || r.Time.Before(e.first)) {
					e.first = r.Time
				}
				if !r.IsRejected() && !r.IsReported() && (e.firstOwn.IsZero() || r.Time.Before(e.firstOwn)) {
					e.firstOwn = r.Time
				}
				if r.ProviderKeyID != "" {
					e.keyProviders[r.Provider] = true
				}
				if len(tail.Rows) == logBlockRows {
					e.blocks = append(e.blocks, tail.freeze())
					tail = nil
					clear(routes)
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	if tail != nil {
		e.blocks = append(e.blocks, tail.freeze())
	}
	e.probes = probes.done()
	return e
}
