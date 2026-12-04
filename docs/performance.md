# Performance checks

Measure the workload you intend to deploy before optimizing. Framework benchmarks use HTTP fixtures, not a running blog or network server. Keep local results and profiles in the ignored `tmp/` directory rather than committing machine-specific output.

## Framework regression checks

Run from the repository root with the Go version in [go.mod](../go.mod), CGO, and a C compiler:

```bash
set -euo pipefail
mkdir -p tmp/performance
export GOTOOLCHAIN=local GOMAXPROCS=2 CGO_ENABLED=1 GOGC=100 GOMEMLIMIT=off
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

[CI](../.github/workflows/ci.yml) runs these allocation, retained-heap, and binary-size checks. [performance-budgets.json](performance-budgets.json) contains the enforced limits and required environment. The checker requires at least five samples and compares medians. It rejects missing results, failed runs, and mismatched Go versions, operating systems, architectures, or parallelism.

CI does not enforce latency budgets. Use `perfcheck -timing` only on the recorded CPU with comparable storage and no competing workload. Review the workload and environment before changing a budget. These checks are regression guards, not production capacity guarantees.

The binary-size budget covers the stripped blog executable, including Go runtime code, SQLite, templates, browser libraries, fonts, and the Go time-zone database. PDF.js is bundled for presentation mode. The time-zone database lets the blog resolve event times on hosts without zoneinfo files. The budget allows modest dependency growth. Binary size does not measure request memory use or the assets downloaded by each reader.

The [RSS limit](blog/content.md#reader-navigation-and-sharing) applies in SQLite before reading post bodies. Unlimited feeds grow with the archive. The cache retains one document until a post/profile change invalidates it or scheduled publication expires it. Conditional requests reuse that document.

## Blog search

Search scans current metadata and text. It is not a full-text index. SQLite checks publication visibility on every public search and orders metadata without sorting Markdown bodies. Results prefer title, tags, summary, then body matches.

The repository caches normalized bodies by content type, ID, and saved version. Metadata and uncached bodies are read in one transaction. The cache holds at most 64 MiB of text and IDs and 16,384 entries, plus map and list overhead.

Run the benchmarks with the environment above:

```sh
go test ./modules/blog -run '^$' -bench '^BenchmarkSearch$/posts=/public/(title|body|unicode|miss)/workers=1$' -benchmem -benchtime=500ms -count=5
go test ./modules/blog -run '^$' -bench '^BenchmarkSearch$/posts=/public/miss/workers=(4|16)$' -benchmem -benchtime=64x -count=5
go test ./modules/blog -run '^$' -bench '^BenchmarkSearch$/posts=/(admin|cold)/' -benchmem -benchtime=500ms -count=5
go test ./modules/blog -run '^$' -bench '^BenchmarkSearchOverflow$' -benchmem -benchtime=10x -count=5
```

Fixtures use temporary SQLite files, a one-connection pool, varied Markdown bodies, drafts, scheduled posts, nested pages, and saved revisions. Regular cases warm the cache first. Cold cases clear it before every search. The overflow case uses 20,000 posts and 2,000 pages, exceeding the cache budget.

Public benchmarks apply the handler's two-second deadline but bypass HTTP rendering and per-client admission. `ns/op` measures throughput-normalized cost. Percentiles include connection-pool waiting and timeouts. Allocation counts measure Go heap traffic, not SQLite's native memory. Short runs do not establish reliable tail latency.

Before deployment, measure mixed reading, writing, and search with cold and warm caches on the target host. Include collections larger than the cache. Search still scans uncached content and shares database capacity with other operations.

## Blog media library

Ordinary library pages read metadata for their displayed images. Text search reads all metadata and usage to preserve ranking before pagination. Usage filters and cleanup listings still inspect all references. Image details and deletion checks limit usage results to the requested images, including references from old hosts and saved revisions. No media catalog or database migration is required.

Scoped usage queries still scan URL indexes. They avoid loading unrelated titles and revision histories into Go. Profile history still needs URL normalization. File enumeration and sorting remain collection-wide because the filesystem owns the upload list.

Run the repository benchmarks with the environment above:

```sh
go test ./modules/blog -run '^$' -bench '^BenchmarkMediaLookups$' -benchmem -benchtime=500ms -count=5
```

Fixtures use temporary SQLite files with 100, 1,000, and 10,000 images. Each image has metadata, three post revisions, and a current reference. Cases read all images, one image, or a 24-image page.

Before timing, each case warms the lookup and checks the expected metadata and usage. Results measure repository lookups and Go allocations. They exclude image bytes, filesystem enumeration, authentication, and HTTP rendering. Keep machine-specific comparisons with local benchmark output.

## Profiling

After creating `tmp/performance`, capture a profile of the workload you want to improve:

```sh
go test ./internal/test/web -run '^$' -bench '^BenchmarkFrameworkLoad$' -benchtime=5s \
  -cpuprofile="$PWD/tmp/performance/cpu.pprof" \
  -memprofile="$PWD/tmp/performance/heap.pprof" \
  -o tmp/performance/web.test
go tool pprof -top tmp/performance/web.test tmp/performance/cpu.pprof
go tool pprof -top -alloc_space tmp/performance/web.test tmp/performance/heap.pprof
```

Profiles can include fixture setup and benchmark calibration even when benchmark timers exclude them. Record the commit, toolchain, machine, storage, settings, and workload when comparing results. Investigate the measured bottleneck before adding a cache, dependency, or abstraction.
