# go-gc

A small Go program that runs GC-intensive workloads against itself, designed to compare the performance of Go's **standard GC** and the experimental **Green Tea GC**.

## How it works

`main.go` runs three workloads back-to-back (15 seconds each). After all workloads finish it prints a summary table using `runtime.MemStats` snapshots taken before and after each workload.

| Workload | What it does | Why it stresses the GC |
|---|---|---|
| `short-lived` | Floods allocator with small byte slices that die immediately | High churn — GC must reclaim garbage fast |
| `long-lived` | Keeps a 500K-entry pool alive, rotating entries continuously | Big live heap — GC must scan more per cycle |
| `concurrent` | All CPU cores allocating simultaneously | Stresses per-P caches and concurrent GC marking |

## Build

```sh
# Standard GC (default)
go build -o bench-std .

# Green Tea GC (experimental in Go 1.25, expected default in Go 1.26)
GOEXPERIMENT=greenteagc go build -o bench-greentea .
```

## Run

```sh
./bench-std
./bench-greentea
```

Example output:

```
Go go1.25.5 | darwin/arm64 | GOMAXPROCS=8

  running short-lived   small objects die immediately
  running long-lived    large live heap survives every cycle
  running concurrent    all CPUs allocating simultaneously

workload      GC cycles   Avg pause   Max pause   GC overhead   Alloc rate
────────      ─────────   ─────────   ─────────   ───────────   ──────────
short-lived   4164        37 µs       232 µs      5.20%         4144 MB/s
long-lived    93          64 µs       200 µs      0.20%         3151 MB/s
concurrent    7991        91 µs       234 µs      24.34%        7768 MB/s
```

## What to compare

Run both binaries and compare the table numbers side by side.

| Metric | What it means | Better value |
|---|---|---|
| GC cycles | How often GC triggered | Depends on workload |
| Avg pause | Mean stop-the-world time | Lower |
| Max pause | Worst-case pause | Lower |
| GC overhead | % of wall time spent in GC pauses | Lower |
| Alloc rate | Raw allocation throughput | Should stay similar across both |

Green Tea GC is expected to reduce **pause times** and **GC overhead**, especially under the `concurrent` workload.

## Verbose mode

If you want to see every individual GC cycle, you can still use Go's built-in trace:

```sh
GODEBUG=gctrace=1 ./bench-std 2>&1
```

Each line shows: cycle number, time, CPU overhead %, STW pause + concurrent mark + STW mark termination (ms), and heap sizes before/after.

## Tuning knobs

These work with either binary:

```sh
GOGC=200 ./bench-greentea          # GC triggers less often, heap grows larger
GOMEMLIMIT=256MiB ./bench-greentea # Cap memory, GC runs more aggressively
```

## Requirements

Go 1.25 or later.
