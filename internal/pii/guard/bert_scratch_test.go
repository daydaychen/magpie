package guard

import (
	"math"
	"math/rand"
	"sync"
	"testing"
)

func quantRef(x []float32) (q []uint8, scale float32, zp int32) {
	lo, hi := rangeOf(x)
	scale = float32(1)
	if hi != lo {
		scale = (hi - lo) / 255
	}
	z := min(float32(255), max(float32(0), 0-lo/scale))
	zp = int32(math.RoundToEven(float64(z)))
	q = make([]uint8, len(x))
	for i, v := range x {
		r := int32(math.RoundToEven(float64(v/scale))) + zp
		q[i] = uint8(min(255, max(0, r)))
	}
	return q, scale, zp
}

func matmulRef(m *qmat, x []float32, rows, t int) []float32 {
	q, xs, xz := quantRef(x)
	s := make([]int8, len(q))
	xsum := make([]int32, rows)
	for r := 0; r < rows; r++ {
		var sum int32
		for i, v := range q[r*m.k : r*m.k+m.k] {
			sum += int32(v)
			s[r*m.k+i] = int8(int32(v) - 128)
		}
		xsum[r] = sum
	}
	out := make([]float32, rows*m.n)
	groups := (m.n + 3) / 4
	parallel(t, groups, func(g0, g1 int) {
		var acc [4]int32
		for g := g0; g < g1; g++ {
			c0 := 4 * g
			nc := min(4, m.n-c0)
			for r := 0; r < rows; r++ {
				a := s[r*m.k : r*m.k+m.k]
				if nc == 4 {
					dot4(a, m.w[c0*m.k:(c0+4)*m.k], &acc)
				} else {
					for j := 0; j < nc; j++ {
						acc[j] = dot(a, m.w[(c0+j)*m.k:(c0+j+1)*m.k])
					}
				}
				for j := 0; j < nc; j++ {
					c := c0 + j
					wz := m.zp[c]
					v := acc[j] + 128*m.sum[c] - wz*xsum[r] - xz*m.sum[c] + int32(m.k)*xz*wz
					out[r*m.n+c] = float32(v) * (xs * m.scale[c])
				}
			}
		}
	})
	return out
}

func TestQuantInt8MatchesRef(t *testing.T) {
	r := rand.New(rand.NewSource(42))
	for _, tc := range []struct {
		rows, k, n int
	}{
		{1, 32, 16},
		{17, 384, 384},
		{64, 384, 1536},
		{33, 1536, 384},
	} {
		x := make([]float32, tc.rows*tc.k)
		for i := range x {
			x[i] = (r.Float32()*2 - 1) * 5
		}
		m := makeTestQMat(r, tc.k, tc.n)
		want := matmulRef(&m, x, tc.rows, 2)
		got := m.matmul(x, tc.rows, 2)
		for i := range want {
			if math.Float32bits(got[i]) != math.Float32bits(want[i]) {
				t.Fatalf("rows=%d k=%d n=%d [%d]: got %v (%#x), want %v (%#x)",
					tc.rows, tc.k, tc.n, i, got[i], math.Float32bits(got[i]), want[i], math.Float32bits(want[i]))
			}
		}
	}
}

func makeTestQMat(r *rand.Rand, k, n int) qmat {
	w := make([]int8, k*n)
	scale := make([]float32, n)
	zp := make([]int32, n)
	sum := make([]int32, n)
	for c := 0; c < n; c++ {
		scale[c] = 0.01 + r.Float32()*0.05
		zp[c] = int32(r.Intn(17) - 8)
		var cs int32
		for i := 0; i < k; i++ {
			v := int8(r.Intn(256) - 128)
			w[c*k+i] = v
			cs += int32(v)
		}
		sum[c] = cs
	}
	return qmat{k: k, n: n, w: w, scale: scale, zp: zp, sum: sum}
}

func makeTestNet(seed int64) *net {
	r := rand.New(rand.NewSource(seed))
	const vocab = 64
	nt := &net{
		word:      make([]uint8, vocab*hidden),
		wordScale: make([]float32, hidden),
		wordZP:    make([]int32, hidden),
		pos:       make([]float32, maxPos*hidden),
		typ:       make([]float32, 2*hidden),
		posIDs:    make([]int64, maxPos),
		embLNw:    make([]float32, hidden),
		embLNb:    make([]float32, hidden),
		labels:    21,
	}
	for i := range nt.word {
		nt.word[i] = uint8(r.Intn(256))
	}
	for i := range nt.wordScale {
		nt.wordScale[i] = 0.02
		nt.wordZP[i] = 128
		nt.embLNw[i] = 1
	}
	for i := range nt.pos {
		nt.pos[i] = (r.Float32()*2 - 1) * 0.1
	}
	for i := range nt.posIDs {
		nt.posIDs[i] = int64(i)
	}
	fl := func(n int, base float32) []float32 {
		out := make([]float32, n)
		for i := range out {
			out[i] = base + (r.Float32()*2-1)*0.05
		}
		return out
	}
	for i := range nt.layers {
		l := &nt.layers[i]
		l.qkv = makeTestQMat(r, hidden, 3*hidden)
		l.qkvBias = fl(3*hidden, 0)
		l.attnOut = makeTestQMat(r, hidden, hidden)
		l.attnBias = fl(hidden, 0)
		l.ln1w = fl(hidden, 1)
		l.ln1b = fl(hidden, 0)
		l.up = makeTestQMat(r, hidden, inter)
		l.upBias = fl(inter, 0)
		l.smooth = fl(inter, 1)
		l.down = makeTestQMat(r, inter, hidden)
		l.downBias = fl(hidden, 0)
		l.ln2w = fl(hidden, 1)
		l.ln2b = fl(hidden, 0)
	}
	nt.cls = makeTestQMat(r, hidden, nt.labels)
	nt.clsBias = fl(nt.labels, 0)
	return nt
}

func TestNetLogitsReuseMatchesFresh(t *testing.T) {
	nt := makeTestNet(7)
	// Run large, then small, then medium to exercise scratch reuse & padding clear.
	seqs := [][]int{
		makeSeq(128),
		makeSeq(17),
		makeSeq(45),
		makeSeq(17),
	}
	var wants [][]float32
	for _, ids := range seqs {
		// Force a fresh scratch per reference run by clearing the pool first.
		bertScratchPool = sync.Pool{New: func() any { return &bertScratch{} }}
		wants = append(wants, nt.logits(ids, 2))
	}
	for i, ids := range seqs {
		got := nt.logits(ids, 2)
		if len(got) != len(wants[i]) {
			t.Fatalf("seq %d: len %d, want %d", i, len(got), len(wants[i]))
		}
		for j := range got {
			if math.Float32bits(got[j]) != math.Float32bits(wants[i][j]) {
				t.Fatalf("seq %d [%d]: got %v (%#x), want %v (%#x)",
					i, j, got[j], math.Float32bits(got[j]), wants[i][j], math.Float32bits(wants[i][j]))
			}
		}
	}
}

func TestNetLogitsConcurrent(t *testing.T) {
	nt := makeTestNet(9)
	ids := makeSeq(32)
	want := nt.logits(ids, 2)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 5; k++ {
				got := nt.logits(ids, 2)
				for i := range want {
					if math.Float32bits(got[i]) != math.Float32bits(want[i]) {
						t.Errorf("concurrent mismatch [%d]: got %v, want %v", i, got[i], want[i])
						return
					}
				}
			}
		}()
	}
	wg.Wait()
}

func makeSeq(n int) []int {
	ids := make([]int, n)
	for i := range ids {
		ids[i] = (i * 7) % 64
	}
	return ids
}

func BenchmarkBertLogits256(b *testing.B) {
	nt := makeTestNet(11)
	ids := makeSeq(256)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = nt.logits(ids, Cores())
	}
}
