// go-gc: GC-intensive workloads for comparing standard GC vs Green Tea GC.
// See README.md for build and run instructions.
package main

import (
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"sync"
	"text/tabwriter"
	"time"
)

const workloadDuration = 15 * time.Second

// node is a pointer-rich type. Every field except value is a pointer,
// so the GC must trace each one — this is where Green Tea GC differs most.
type node struct {
	left, right *node
	next        *node
	value       int
}

type result struct {
	name        string
	gcCycles    uint32
	pauseAvgUs  float64
	pauseMaxUs  float64
	overheadPct float64
	allocRateMB float64
}

func main() {
	fmt.Printf("Go %s | %s/%s | GOMAXPROCS=%d\n\n",
		runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.GOMAXPROCS(0))

	results := []result{
		measure("short-lived", "small objects die immediately", shortLived),
		measure("long-lived", "large live heap survives every cycle", longLived),
		measure("concurrent", "all CPUs allocating simultaneously", concurrent),
		measure("ptr-heavy", "pointer-rich trees, GC must trace every field", ptrHeavy),
	}

	printTable(results)
}

func measure(name, desc string, fn func(stop <-chan struct{})) result {
	fmt.Printf("  running %-12s  %s\n", name, desc)

	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	start := time.Now()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(stop)
	}()
	time.Sleep(workloadDuration)
	close(stop)
	<-done
	elapsed := time.Since(start)

	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)

	cycles := after.NumGC - before.NumGC
	pauseTotalNs := after.PauseTotalNs - before.PauseTotalNs
	totalAlloc := after.TotalAlloc - before.TotalAlloc

	avgUs := 0.0
	if cycles > 0 {
		avgUs = float64(pauseTotalNs) / float64(cycles) / 1e3
	}

	// Max pause from the ring buffer (stores last 256 GC pauses).
	// For GC cycle k, its pause is at index (k-1) % 256.
	maxUs := 0.0
	for k := int(before.NumGC) + 1; k <= int(after.NumGC); k++ {
		if us := float64(after.PauseNs[(k-1)%256]) / 1e3; us > maxUs {
			maxUs = us
		}
	}

	return result{
		name:        name,
		gcCycles:    cycles,
		pauseAvgUs:  avgUs,
		pauseMaxUs:  maxUs,
		overheadPct: float64(pauseTotalNs) / float64(elapsed.Nanoseconds()) * 100,
		allocRateMB: float64(totalAlloc) / elapsed.Seconds() / (1 << 20),
	}
}

func printTable(results []result) {
	fmt.Println()
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "workload\tGC cycles\tAvg pause\tMax pause\tGC overhead\tAlloc rate")
	fmt.Fprintln(w, "────────\t─────────\t─────────\t─────────\t───────────\t──────────")
	for _, r := range results {
		fmt.Fprintf(w, "%s\t%d\t%.0f µs\t%.0f µs\t%.2f%%\t%.0f MB/s\n",
			r.name, r.gcCycles, r.pauseAvgUs, r.pauseMaxUs, r.overheadPct, r.allocRateMB)
	}
	w.Flush()
}

// shortLived floods the allocator with small byte slices that die immediately.
// High allocation rate, near-zero live heap — tests GC reclaim speed.
func shortLived(stop <-chan struct{}) {
	rng := rand.New(rand.NewSource(1))
	for {
		select {
		case <-stop:
			return
		default:
		}
		s := make([]byte, 64+rng.Intn(512))
		s[0] = 1
		_ = s
	}
}

// longLived maintains a large pool of live objects that survive every GC cycle.
// Tests GC scan cost when the heap is mostly live data.
func longLived(stop <-chan struct{}) {
	const poolSize = 500_000
	pool := make([][]byte, poolSize)
	rng := rand.New(rand.NewSource(2))
	i := 0
	for {
		select {
		case <-stop:
			return
		default:
		}
		pool[i%poolSize] = make([]byte, 128+rng.Intn(128))
		i++
	}
}

// ptrHeavy builds and discards binary trees made of pointer-rich nodes.
// The GC must follow every pointer in the tree to determine liveness —
// exactly the workload that Green Tea GC's new scanning algorithm targets.
func ptrHeavy(stop <-chan struct{}) {
	rng := rand.New(rand.NewSource(3))

	var build func(depth int) *node
	build = func(depth int) *node {
		if depth == 0 {
			return &node{value: rng.Intn(1000)}
		}
		return &node{
			left:  build(depth - 1),
			right: build(depth - 1),
			next:  &node{value: rng.Intn(1000)},
			value: depth,
		}
	}

	for {
		select {
		case <-stop:
			return
		default:
		}
		_ = build(12) // 2^12 = 4096 nodes per tree, ~3× pointers per node
	}
}

// concurrent runs all CPU cores allocating at the same time.
// Stresses per-P allocation caches and concurrent GC marking.
func concurrent(stop <-chan struct{}) {
	var wg sync.WaitGroup
	for id := range runtime.NumCPU() {
		wg.Go(func() {
			rng := rand.New(rand.NewSource(int64(id + 42)))
			for {
				select {
				case <-stop:
					return
				default:
				}
				s := make([]byte, 64+rng.Intn(32*1024))
				s[0] = byte(id)
				_ = s
			}
		})
	}
	wg.Wait()
}
