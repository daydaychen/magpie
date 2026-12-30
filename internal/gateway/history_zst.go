package gateway

// Compressed route history: a day's routes are kept in blocks of a few
// dozen routes, each block a zstd frame appended to the day's file, with a
// small sidecar index (.idx) of fixed records giving each block's offset,
// length and route count. The JSONL text is what it always was, only
// compressed before it is written: a busy day's ~5 KB route is ~0.4 KB on
// disk, and the writes are as small as the reads that ask for the latest
// routes, the day's counts or one route by id.
//
// Older days keep their plain .jsonl and .jsonl.gz files, which stay
// readable beside these.

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	zstSuffix      = ".jsonl.zst"
	zstIndexSuffix = ".jsonl.zst.idx"
	// zstIdxRecord is one index record: offset int64, length int64, count int32.
	zstIdxRecord = 20
	// historyBlockRoutes is how many routes a block gathers, and
	// historyBlockBytes how many bytes of JSONL, whichever comes first.
	historyBlockRoutes = 64
	historyBlockBytes  = 512 << 10
)

type zstBlock struct {
	off, length int64
	n           int
}

var zstdCodec struct {
	sync.Mutex
	enc *zstd.Encoder
	dec *zstd.Decoder
}

func zstdEncoderLocked() *zstd.Encoder {
	if zstdCodec.enc == nil {
		enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1))
		if err != nil {
			return nil
		}
		zstdCodec.enc = enc
	}
	return zstdCodec.enc
}

func zstdDecoderLocked() *zstd.Decoder {
	if zstdCodec.dec == nil {
		dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil
		}
		zstdCodec.dec = dec
	}
	return zstdCodec.dec
}

func isZstPath(path string) bool { return strings.HasSuffix(path, zstSuffix) }

func zstIndexPath(path string) string { return path + ".idx" }

// appendZstBlock compresses lines as one block and appends it to path,
// then records the block in its index. A crash between the two leaves an
// unreferenced frame at the end of the data file, which readers skip.
func appendZstBlock(path string, lines [][]byte) error {
	if len(lines) == 0 {
		return nil
	}
	var raw []byte
	for _, l := range lines {
		raw = append(raw, l...)
		raw = append(raw, '\n')
	}
	zstdCodec.Lock()
	enc := zstdEncoderLocked()
	var comp []byte
	if enc != nil {
		comp = enc.EncodeAll(raw, make([]byte, 0, len(raw)/4+64))
	}
	zstdCodec.Unlock()
	if comp == nil {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	off, err := f.Seek(0, 2)
	if err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(comp); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	rec := make([]byte, zstIdxRecord)
	binary.LittleEndian.PutUint64(rec[0:8], uint64(off))
	binary.LittleEndian.PutUint64(rec[8:16], uint64(len(comp)))
	binary.LittleEndian.PutUint32(rec[16:20], uint32(len(lines)))
	idx, err := os.OpenFile(zstIndexPath(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	// a record a crash cut short is dropped, so the next starts on a record boundary
	if fi, err := idx.Stat(); err == nil && fi.Size()%zstIdxRecord != 0 {
		idx.Truncate(fi.Size() - fi.Size()%zstIdxRecord)
	}
	if _, err = idx.Seek(0, 2); err == nil {
		_, err = idx.Write(rec)
	}
	if cerr := idx.Close(); err == nil {
		err = cerr
	}
	return err
}

// readZstIndex reads a day's index records that point inside its data
// file; a record cut short or past the data is dropped.
func readZstIndex(path string) []zstBlock {
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	size := fi.Size()
	b, err := os.ReadFile(zstIndexPath(path))
	if err != nil {
		return nil
	}
	return zstBlocksOf(b, 0, size)
}

// readZstIndexFrom reads index records from byte from on, giving them and
// the offset they end at.
func readZstIndexFrom(path string, from int64) ([]zstBlock, int64) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, from
	}
	b, err := os.ReadFile(zstIndexPath(path))
	if err != nil || from > int64(len(b)) {
		return nil, from
	}
	blocks := zstBlocksOf(b[from:], from, fi.Size())
	return blocks, from + int64(len(blocks))*zstIdxRecord
}

func zstBlocksOf(b []byte, base, dataSize int64) []zstBlock {
	n := len(b) / zstIdxRecord
	out := make([]zstBlock, 0, n)
	for i := 0; i < n; i++ {
		rec := b[i*zstIdxRecord:]
		blk := zstBlock{
			off:    int64(binary.LittleEndian.Uint64(rec[0:8])),
			length: int64(binary.LittleEndian.Uint64(rec[8:16])),
			n:      int(binary.LittleEndian.Uint32(rec[16:20])),
		}
		if blk.n <= 0 || blk.off < 0 || blk.length <= 0 || blk.off+blk.length > dataSize {
			break
		}
		out = append(out, blk)
	}
	return out
}

// readZstBlocks decodes blocks of path in order, calling f with each route
// line, stopping when f returns false.
func readZstBlocks(path string, blocks []zstBlock, f func([]byte) bool) {
	if len(blocks) == 0 {
		return
	}
	data, err := os.Open(path)
	if err != nil {
		return
	}
	defer data.Close()
	comp := make([]byte, 0, 64<<10)
	for _, blk := range blocks {
		if cap(comp) < int(blk.length) {
			comp = make([]byte, blk.length)
		}
		comp = comp[:blk.length]
		if _, err := data.ReadAt(comp, blk.off); err != nil {
			return
		}
		raw, ok := decodeZstFrame(comp)
		if !ok {
			continue
		}
		for len(raw) > 0 {
			i := bytes.IndexByte(raw, '\n')
			var line []byte
			if i < 0 {
				line, raw = raw, nil
			} else {
				line, raw = raw[:i], raw[i+1:]
			}
			line = bytes.TrimSpace(line)
			if len(line) > 0 && !f(line) {
				return
			}
		}
	}
}

func decodeZstFrame(comp []byte) ([]byte, bool) {
	zstdCodec.Lock()
	dec := zstdDecoderLocked()
	var out []byte
	var err error
	if dec != nil {
		out, err = dec.DecodeAll(comp, nil)
	}
	zstdCodec.Unlock()
	if dec == nil || err != nil {
		return nil, false
	}
	return out, true
}

// readZstDay calls f with each route line of path.
func readZstDay(path string, f func([]byte) bool) {
	readZstBlocks(path, readZstIndex(path), f)
}

// readZstDayTail calls f with the last want routes of path, oldest first,
// decoding only the blocks that reach them.
func readZstDayTail(path string, want int, f func([]byte) bool) {
	blocks := readZstIndex(path)
	if len(blocks) == 0 {
		return
	}
	n, start := 0, len(blocks)
	for i := len(blocks) - 1; i >= 0; i-- {
		n += blocks[i].n
		start = i
		if n >= want {
			break
		}
	}
	readZstBlocks(path, blocks[start:], f)
}

// tallyZst is a day's route count from its index.
func tallyZst(d dayFile) counted {
	blocks := readZstIndex(d.path)
	n := 0
	for _, b := range blocks {
		n += b.n
	}
	return counted{size: d.size, n: n, zst: true}
}

// historyZstFlushAfter is how long saveRoute gathers routes before writing
// a block. In a test binary it is 0, each route written at once.
var historyZstFlushAfter = func() time.Duration {
	if testing.Testing() {
		return 0
	}
	return 2 * time.Second
}()

var routeBuf struct {
	sync.Mutex
	path  string
	lines [][]byte
	bytes int
	timer *time.Timer
}

// flushRouteBuf writes what saveRoute has gathered to its day's file.
func flushRouteBuf() {
	routeBuf.Lock()
	flushRouteBufLocked()
	routeBuf.Unlock()
}

func flushRouteBufLocked() {
	if routeBuf.timer != nil {
		routeBuf.timer.Stop()
		routeBuf.timer = nil
	}
	if len(routeBuf.lines) == 0 {
		return
	}
	path, lines := routeBuf.path, routeBuf.lines
	routeBuf.lines, routeBuf.bytes = nil, 0
	_ = appendZstBlock(path, lines)
}

// bufferRoute adds a marshalled route to the day's block, writing it when
// the block is full or the day changes.
func bufferRoute(path string, line []byte) {
	routeBuf.Lock()
	defer routeBuf.Unlock()
	if routeBuf.path != path && len(routeBuf.lines) > 0 {
		flushRouteBufLocked()
	}
	routeBuf.path = path
	routeBuf.lines = append(routeBuf.lines, line)
	routeBuf.bytes += len(line) + 1
	if historyZstFlushAfter <= 0 || len(routeBuf.lines) >= historyBlockRoutes || routeBuf.bytes >= historyBlockBytes {
		flushRouteBufLocked()
		return
	}
	if routeBuf.timer == nil {
		routeBuf.timer = time.AfterFunc(historyZstFlushAfter, flushRouteBuf)
	}
}
