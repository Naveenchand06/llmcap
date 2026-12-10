package hw

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// Memory bandwidth benchmark sizing. The buffer must be far larger than any
// CPU cache (including Apple's system-level cache and AMD's 3D V-Cache), or
// the result measures cache, not RAM.
const (
	benchBytes    = 256 << 20
	benchMinBytes = 96 << 20
	benchPasses   = 3
)

var benchSink atomic.Uint64

// MeasureRAMBandwidth estimates sustained RAM read bandwidth in GB/s
// (decimal) by summing a large buffer from every CPU core at once and taking
// the best of a few passes. It takes about a quarter of a second.
//
// LLM decoding is memory-bound: each token reads all the weights once, so a
// parallel streaming read is the access pattern that matters. freeBytes caps
// the buffer at 1/8 of free memory; it returns 0 (unknown) if that leaves too
// little to measure RAM rather than cache.
func MeasureRAMBandwidth(freeBytes uint64) float64 {
	size := uint64(benchBytes)
	if freeBytes > 0 && freeBytes/8 < size {
		size = freeBytes / 8
	}
	if size < benchMinBytes {
		return 0
	}
	buf := make([]uint64, size/8)
	for i := range buf { // fault every page in before timing
		buf[i] = uint64(i)
	}

	workers := runtime.GOMAXPROCS(0)
	chunk := len(buf) / workers
	best := 0.0
	for pass := 0; pass < benchPasses; pass++ {
		var wg sync.WaitGroup
		start := time.Now()
		for w := 0; w < workers; w++ {
			lo, hi := w*chunk, (w+1)*chunk
			if w == workers-1 {
				hi = len(buf)
			}
			wg.Add(1)
			go func(s []uint64) {
				defer wg.Done()
				benchSink.Add(sum(s))
			}(buf[lo:hi])
		}
		wg.Wait()
		if secs := time.Since(start).Seconds(); secs > 0 {
			best = math.Max(best, float64(len(buf)*8)/secs/1e9)
		}
	}
	return math.Round(best)
}

// sum reads s with eight independent accumulators, so the loop is limited by
// memory, not by a chain of dependent adds.
func sum(s []uint64) uint64 {
	var a, b, c, d, e, f, g, h uint64
	for len(s) >= 8 {
		a += s[0]
		b += s[1]
		c += s[2]
		d += s[3]
		e += s[4]
		f += s[5]
		g += s[6]
		h += s[7]
		s = s[8:]
	}
	for _, v := range s {
		a += v
	}
	return a + b + c + d + e + f + g + h
}
