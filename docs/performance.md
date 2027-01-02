# Performance checks

Run these commands from the repository root with the Go version in [go.mod](../go.mod), CGO and a C compiler. Record the commit, toolchain, machine, storage, settings and workload when comparing runs.

## Framework and blog budgets

[CI](../.github/workflows/ci.yml) checks framework allocations and retained heap separately from the stripped blog executable. The [24,600,000-byte limit](performance-budgets.json) covers all of `cmd/web`, including SQLite, templates, scripts and artwork. The reference build runs on GitHub’s `ubuntu-24.04` runner with Linux amd64 and CGO enabled. A different C compiler or linker can change the file size. If the build exceeds the limit, CI lists the compilers and the largest embedded files.

```bash
set -euo pipefail
mkdir -p tmp/performance
export GOMAXPROCS=2 CGO_ENABLED=1 GOGC=100 GOMEMLIMIT=off
{
  go version
  go test -run '^$' -bench 'Benchmark(RenderTemplates|Middleware|Session|Framework)' \
    -benchmem -benchtime=500ms -count=5 \
    ./pkg/components/content ./pkg/services/middleware ./pkg/services/session ./internal/test/web
} | tee tmp/performance/results.txt
go build -trimpath -ldflags='-s -w' -o tmp/performance/web ./cmd/web
go run ./internal/test/perfcheck -results tmp/performance/results.txt -binary tmp/performance/web
HS_TEST_PERFORMANCE=1 go test -v -count=5 ./internal/test/web -run '^TestFrameworkHeapBudget$'
```

The checker compares benchmark medians from at least five samples. Use `perfcheck -timing` only on the recorded CPU with comparable storage and no competing workload. CI has no latency budget. Framework fixtures run without a network server.

## Blog response cache

```sh
go test ./modules/blog -run '^$' -bench '^BenchmarkPublicResponseCache$' -benchmem -benchtime=500ms -count=5
```

This compares uncached, cold and warm requests for one Markdown post through the HTTP handler. Cold reads clear the cache before each request. Warm reads reuse one response. Measure the actual hit rate on your deployment.

## Blog search

Search scans visible content. The cache holds up to 64 MiB of normalized text and IDs and 16,384 entries. Use the environment above.

```sh
go test ./modules/blog -run '^$' -bench '^BenchmarkSearch$/posts=/public/(title|body|unicode|miss)/workers=1$' -benchmem -benchtime=500ms -count=5
go test ./modules/blog -run '^$' -bench '^BenchmarkSearch$/posts=/public/miss/workers=(4|16)$' -benchmem -benchtime=64x -count=5
go test ./modules/blog -run '^$' -bench '^BenchmarkSearch$/posts=/(admin|cold)/' -benchmem -benchtime=500ms -count=5
go test ./modules/blog -run '^$' -bench '^BenchmarkSearchOverflow$' -benchmem -benchtime=10x -count=5
```

Regular runs warm the cache. Cold runs clear it before each search. The overflow case uses 20,000 posts and 2,000 pages. Public cases use the two-second deadline and skip HTTP rendering and rate limits.

`ns/op` measures cost per operation across workers. Percentiles include pool waits and timeouts. Go allocations exclude SQLite’s native memory. Before deploying, measure mixed reads, writes and searches on the target host with data larger than the cache.

## Blog media library

```sh
go test ./modules/blog -run '^$' -bench '^BenchmarkMediaLookups$' -benchmem -benchtime=500ms -count=5
```

Compare warmed repository lookups for one image, a 24-image page and the entire library at 100, 1,000 and 10,000 images. Each image has three revisions and a current reference. File enumeration, authentication and rendering are outside the measurement.

## Profiling

After creating `tmp/performance`, capture CPU and allocation profiles for the workload you want to improve.

```sh
go test ./internal/test/web -run '^$' -bench '^BenchmarkFrameworkLoad$' -benchtime=5s \
  -cpuprofile="$PWD/tmp/performance/cpu.pprof" \
  -memprofile="$PWD/tmp/performance/heap.pprof" \
  -o tmp/performance/web.test
go tool pprof -top tmp/performance/web.test tmp/performance/cpu.pprof
go tool pprof -top -alloc_space tmp/performance/web.test tmp/performance/heap.pprof
```

Profiles can include fixture setup and benchmark calibration even when timers exclude them.
