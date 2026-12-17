# JSON vs Protobuf in Go: a benchmark comparison

Measured comparison of JSON and Protobuf serialization in Go — CPU
(marshal / unmarshal / round-trip ns/op and MB/s), memory (B/op,
allocs/op, GC garbage rate) and wire size (raw + gzip) — across
**9 codecs** and **5 real-world-shaped payloads**, from a 155-byte event
to a 134 KB batch.

> **Reference machine for the numbers below:** Raspberry Pi 4 Model B
> (4× Arm Cortex-A72), Go 1.27.4, linux/arm64. Absolute numbers will be
> several× faster on a modern server CPU; the *ratios* are the result.
> Re-run on your own hardware/architecture before deciding — see
> [Reproduce](#reproduce). Full generated tables: [RESULTS.md](RESULTS.md);
> raw `go test -bench` output: [results/bench.txt](results/bench.txt).

## TL;DR — What to use for best performance

| Workload / Goal | Best Pick | Why (Measured) | Trade-offs / Notes |
|---|---|---|---|
| **Fastest drop-in JSON** (public HTTP APIs, browser clients) | **`goccy/go-json`** *(or `sonic` on x86_64 / string-heavy logs)* | **2.2×–2.8×** faster than `encoding/json`, flat **2 marshal allocs/op**, drop-in API (`encoding/json/v2` is only 1.1×–1.2× here). | Still ~2×–5× slower than fast Protobuf (~6×–15× slower on numeric arrays). |
| **Fastest production upstream Protobuf** (small schema count) | **`vtprotobuf`** *(+ reused output buffer via `MarshalToSizedBufferVT`)* | **3.5×–12.4×** faster than stdlib JSON, flat **2 marshal allocs** (**0 allocs** & ~2× faster again with a reused buffer). | Skips UTF-8 validation & `Reset()`; `O(N)` generated code (**5.1 MiB** for 512 types) overflows L1i/L2 cache on large schemas; no `API_OPAQUE`. |
| **Fastest Protobuf overall** (zero codegen, large schemas `N ≫ 10` types) | **`protobuf-fast`** ([`tillknuesting/protobuf-go`](https://github.com/tillknuesting/protobuf-go)) | **#1 round-trip in 4/5 scenarios** (**4.5×–15.0×** vs stdlib JSON; up to **28% faster** than `vtprotobuf` single-type and **2.96× faster** at 256 types); **5×–20× fewer decode allocs**; **44 KiB** `O(1)` VM `.text`; 100% UTF-8 & `Reset()`. | Fork of `google.golang.org/protobuf` (upstream PRs [#125–#128](https://github.com/protocolbuffers/protobuf-go/pull/128) open). |
| **Proxies / routers / partial reads** (forward untouched submessages) | **Protobuf `API_OPAQUE` + `[lazy = true]`** *(best with `protobuf-fast`)* | **14.6× faster** than Stock Open (`LargeBatch` Proxy RT: **364 µs / 6 allocs** vs 5,308 µs / 17,874 allocs; **4.8× faster** than `vtprotobuf`). | Slower if every caller always reads all nested fields; requires Opaque API. |
| **Read-only dynamic ingestion / validation / transcoding** (`protoreflect`) | **`hyperpb-go`** (`buf.build/go/hyperpb`, reused `Shared` arena + `WithAllowAlias`) | **0 allocs/op** decode (**1.15 µs** SmallEvent, **3.20 µs** MediumOrder, **444 µs** LargeBatch, **1.12 GB/s** Telemetry); `O(1)` VM immune to L1i thrashing. | Upstream v0.1.3 is read-only (`Set` panics, generic `proto.Marshal` fallback); `Shared.Free()` requires manual lifetime care; avoid v0.1.3 PGO on `repeated string`. |
| **Dynamic read/write Protobuf, enrichment proxies & zero-alloc typed handles** | **`hyperpb-rw`** ([`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go), `Shared` arena + `MarshalAppend` + Tier 3 `MustBind[S]`) | **4.4×–13.2× faster Marshal** than stock `hyperpb` (**840 ns** SmallEvent, **3.13 µs** LogEntry @ 564 MB/s, **58.5 µs** Telemetry @ 616 MB/s, 0 allocs); **1.6×–2.7× faster RoundTrip** than `vtprotobuf` (0 allocs); **Tier 3 `MustBind[S]`** makes field reads **6.4×–7.6× faster** than `protoreflect` (0 allocs) and beats `vtprotobuf` on Read-Modify-Write for **both `SmallEvent` (2.58 µs, 0 allocs, 1.25×) and `LogEntry` (9.71 µs, 0 allocs, 2.35×)**! | Uses typed field handles (`f.Page.Set(m, ...)`) or `protoreflect` instead of generated Go structs; `Shared.Free()` requires manual lifetime care in arena mode; hardened (2 GiB bounds, 10k recursion limits), passes `prototest.Message` (12 types), `-tags=debug`, `-race`, & 72k differential fuzz execs. |
| **Numeric / IoT time-series arrays** (packed floats & ints) | **Any binary Protobuf** (`protobuf-fast`, official `protobuf`, `vtprotobuf`, or `hyperpb-arena`) | **12×–15× faster** round-trip than stdlib JSON (**1.12 GB/s** zero-copy decode in `hyperpb-arena`); packed scalars skip decimal formatting. | JSON loses badly whenever numbers dominate the payload. |
| **Avoid on hot paths** | **`protojson`** & unoptimized stock **`google.golang.org/protobuf`** | `protojson` is **2×–4× slower than stdlib JSON**; stock `protobuf` loses to `goccy` JSON on 4/5 payloads due to reflective maps & two-pass marshaling. | Great for debugging, config, or cold control planes — not high-RPS data planes. |

![Animated summary: JSON vs Protobuf in Go](assets/linkedin/json-vs-protobuf-linkedin.gif?v=4)

*Shareable 1200×627 animated summary ([GIF](assets/linkedin/json-vs-protobuf-linkedin.gif?v=4) · [poster PNG](assets/linkedin/json-vs-protobuf-linkedin-poster.png?v=4)), generated by `assets/linkedin/make_gif.py` from the data below.*

![Round-trip speedup vs stdlib JSON](charts/speedup.svg?v=6)

### Key Findings

- **"Protobuf is faster than JSON" is not automatic in Go.** With the
  *official* `google.golang.org/protobuf` runtime, round-trips were
  **slower than the fastest JSON library (goccy) in 4 of 5 scenarios**
  (e.g. MediumOrder: protobuf 33,564 ns vs goccy 21,521 ns). The format
  is cheaper; the reflection-based implementation gives much of it back.
- **Update — you don't actually need codegen to beat JSON *or* `vtprotobuf`:**
  a zero-codegen table-driven VM fork ([`tillknuesting/protobuf-go`](https://github.com/tillknuesting/protobuf-go),
  shown as **`protobuf-fast`** in the charts below) takes **#1 overall
  round-trip in 4 of 5 scenarios** (**4.5×–15.0× faster than stdlib JSON**,
  up to **28% faster than `vtprotobuf`**) while preserving 100% Proto3 UTF-8
  validation and cutting Unmarshal allocations **5×–20×** (`LargeBatch`:
  11,873 → **1,087 allocs**; `LogEntry`: 140 → **7 allocs**). See
  [Update: Can a zero-codegen table-driven runtime beat codegen?](#update-can-a-zero-codegen-table-driven-runtime-beat-codegen).
- **Reference — `hyperpb-go` (`buf.build/go/hyperpb v0.1.3`) shows the
  read-only arena ceiling:** Buf's pure-Go UPB-style table-driven dynamic
  parser (`protoreflect.Message`, read-only, no mutation, no custom Marshal)
  trails `protobuf-fast` in safe fresh-allocation mode on 3 of 5 scenarios
  (`SmallEvent` 3,972 vs 2,660 ns, `MediumOrder` 8,716 vs 7,896 ns,
  `LogEntry` 15,832 vs 11,474 ns), wins `LargeBatch` (**966 µs / 16 allocs**)
  by replacing 500 Go `map`s with arena SwissTables, and reaches **0 allocs/op**
  (1.15 µs SmallEvent, 3.20 µs MediumOrder, 32.2 µs Telemetry @ 1.1 GB/s) when
  reusing `hyperpb.Shared` + `WithAllowAlias(true)`. See
  [Reference: `hyperpb-go` (read-only dynamic Unmarshal)](#reference-hyperpb-go-read-only-dynamic-unmarshal).
- **Update — we forked `hyperpb-go` to add single-pass Marshal, full GC-safe mutation, and Tier 3 zero-reflection typed field handles ([`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go), `hyperpb-rw`):**
  by tagging mutated arena strings/bytes with bit 63 of `zc.Range` (0 GC write barriers), adding tombstone deletion (`0x7e`) & resizing to `swiss.Table`, copy-on-write lists, a single-pass table-driven backward marshaler (`ProtoMethods().Marshal` with `Size == nil`), compile-once typed field handles (`hyperpb.MustBind[S](ty)` with stenciled non-generic SwissTable lookups), and recursion/2 GiB bounds hardening (verified across 72,469 differential fuzz executions, `-tags=debug`, and `-race`), **`hyperpb-rw`** cuts Marshal latency **4.4×–13.2×** vs upstream `v0.1.3`, beats `vtprotobuf` on **all 5 RoundTrips** (**1.59×–2.68×**, **0 allocs** in arena mode), makes pure field reads **6.4×–7.6× faster than `protoreflect`** (`3 → 0 allocs`), and runs full Read-Modify-Write at **0 allocs/op** — beating `vtprotobuf` codegen on **both `SmallEvent` (2.58 µs vs 3.23 µs, 1.25×) and `LogEntry` (9.71 µs vs 22.86 µs, 2.35×)** while passing Google's official `prototest.Message` suite. See [Update: Forking `hyperpb-go` for Read/Write + Fast Marshal + Tier 3 Typed Handles](#update-forking-hyperpb-go-for-readwrite--fast-marshal--tier-3-typed-handles-tillknuestinghyperpb-go).
- **Among upstream production Protobuf options, `vtprotobuf` (codegen) is the fastest off-the-shelf pick**:
  **3.5×–12.4× faster than stdlib JSON and ~2× faster than goccy**, with a
  flat **2 allocs/op** to marshal anything — and with a reused output buffer
  (`MarshalToSizedBufferVT`), marshal drops to **0 allocs** and roughly halves
  again (`SmallEvent` 661 ns vs 1,269 ns). Watch out for L1i/L2 code bloat
  on large schemas and skipped UTF-8 validation.
- **Numeric-heavy payloads are Protobuf's blowout**: telemetry
  round-trip is **12×–15× faster** than stdlib JSON and ~5×–6× faster
  than the best JSON library. Parsing/formatting float text dominates
  JSON; packed binary scalars are nearly a `memcpy`.
- **Wire size: Protobuf is 50–93% of JSON raw** — but the advantage is
  payload-dependent (string-heavy logs: only 7% smaller) and **gzip
  largely erases it**: for the 500-event batch, gzipped JSON (22,073 B)
  is actually *smaller* than gzipped Protobuf (24,564 B), because
  repeated JSON field names compress to almost nothing.
- **Among JSON libraries, `goccy/go-json` is the drop-in speed pick**
  (2.2–2.8× stdlib round-trip, 2 marshal allocs everywhere).
  `encoding/json/v2` (new in Go 1.27) is only ~1.1–1.2× stdlib here.
  Code-generated `easyjson` no longer beats the best reflection
  libraries on these shapes.
- **protojson is for debugging/transcoding, never a hot path**:
  2–4× slower than stdlib JSON with 3–8× the allocations.
- **Memory**: in standard decoders, decoding allocates roughly the same
  object graph (~5,870 allocs for `LargeBatch` in JSON & `vtprotobuf`;
  11,873 in official `protobuf`), whereas string-slab coalescing
  (`protobuf-fast`: **1,087 allocs**) and custom arena maps
  (`hyperpb`: **16 allocs**, `hyperpb-arena`: **0 allocs**) break through
  that floor dramatically.

## Reproduce

```bash
go test ./... -count=1                                   # correctness: 45 round-trips + interop
go run ./cmd/report -out RESULTS.md                       # aggregated tables (this README's data)
go run ./cmd/charts                                       # regenerate charts/*.svg from RESULTS.md
python3 assets/linkedin/make_gif.py                       # regenerate the LinkedIn GIF (requires Pillow)
go test ./bench/ -bench=. -benchmem -benchtime=1s -count=3  # full native benchmarks
go test ./bench/ -bench='BenchmarkMarshal/MediumOrder' -benchmem  # one cell
go test ./bench/ -run TestWireSizes -v                    # wire sizes only
make bench        # full suite -> results/bench.txt   (see Makefile)
```

Generated code (protobuf, vtprotobuf, easyjson) is committed, so the
benchmarks run without `protoc`. To regenerate after editing
`proto/bench.proto`, see `scripts/gen.sh`.

## What's being measured

### Codecs (9 + experimental arena, zero-codegen fork, and `hyperpb-go` reference)

| Codec | Module | Impl. approach |
|---|---|---|
| `stdjson` | `encoding/json` (stdlib) | reflection |
| `jsonv2` | `encoding/json/v2` (stdlib, Go 1.27) | reflection (rewritten) |
| `goccy` | `github.com/goccy/go-json` v0.12.0 | reflection + cached encoders |
| `sonic` | `github.com/bytedance/sonic` v1.15.5 | JIT/asm-accelerated |
| `segmentio` | `github.com/segmentio/encoding/json` v0.5.4 | reflection + asm helpers |
| `easyjson` | `github.com/mailru/easyjson` v0.9.2 | code generation |
| `protobuf` | `google.golang.org/protobuf` v1.36.12 | reflection (official) |
| `protobuf-arena` **(experimental)** | patched `google.golang.org/protobuf` v1.36.12 + `GOEXPERIMENT=arenas` (separate `arena/` module) | reflection + arena allocation |
| `vtprotobuf` | `github.com/planetscale/vtprotobuf` v0.6.0 | code generation |
| `protobuf-fast` **(fork)** | [`github.com/tillknuesting/protobuf-go`](https://github.com/tillknuesting/protobuf-go) | table-driven 32 B opcode VM (zero codegen, drop-in Go structs) |
| `hyperpb` **(reference, unmarshal-only)** | `buf.build/go/hyperpb` v0.1.3 | pure-Go UPB-style TDP VM + custom arena (`protoreflect`, read-only, safe default) |
| `hyperpb-arena` **(reference, unmarshal-only)** | `buf.build/go/hyperpb` v0.1.3 | same TDP VM with reused `Shared` arena (`Free()`) + `WithAllowAlias` zero-copy |
| `hyperpb-rw` / `hyperpb-rw-arena` **(fork)** | [`github.com/tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go) | Tier 1 single-pass backward Marshal + Tier 2 bit-63 arena mutation & tombstone SwissTables (passes `prototest.Message`) |
| `protojson` | `google.golang.org/protobuf/encoding/protojson` | reflection, JSON output |

Deliberately excluded: `gogo/protobuf` and `json-iterator` (both
unmaintained), and `github.com/golang/protobuf` v1 (a shim over the
official runtime, so identical performance). MessagePack/CBOR/etc. are
out of scope.

### Scenarios (5) — same logical data in both formats

Defined once in `proto/bench.proto`, mirrored field-for-field as Go
structs in `internal/model/`, generated deterministically
(`internal/model/datasets.go`, fixed seed).

| Scenario | Real-world shape | JSON size |
|---|---|--:|
| `SmallEvent` | analytics/Kafka/API event, 10 fields, 3-entry map | 267 B |
| `MediumOrder` | nested REST resource: order + customer + 5 items, maps/tags | 968 B |
| `LargeBatch` | list API / bulk import: 500 × SmallEvent | 134,400 B |
| `Telemetry` | IoT time series: 2,000 float64 + 2,000 int64 + 2,000 float32 | 51,470 B |
| `LogEntry` | structured log: long strings, stack trace, 20-entry map | 1,895 B |

### Method

- Two independent harnesses over one scenario/codec registry
  (`internal/codecs`): native `go test -bench -benchmem`
  (`bench/bench_test.go`, 149 benchmarks incl. a parallel-marshal set)
  and `cmd/report`, which calibrates each cell to ~300 ms, takes the min
  of 3 runs, and derives B/op + allocs/op from `runtime.MemStats`
  deltas. Spot cells agree within ~5% and no ranking differs between
  the two.
- Every benchmark first round-trips once (a codec that encodes garbage
  fails before timing); correctness is additionally asserted for all
  45 scenario×codec pairs in `TestRoundTrip`, plus official↔vtprotobuf
  byte interop.
- Decoded/encoded results are sunk to a package-level variable so the
  compiler cannot elide the work.
## Results

### Wire size

| Scenario | JSON B | Protobuf B | Proto/JSON | JSON gzip B | Proto gzip B | ProtoJSON B |
|---|--:|--:|--:|--:|--:|--:|
| SmallEvent | 267 | 155 | 58% | 217 | 180 | 274 |
| MediumOrder | 968 | 481 | 50% | 515 | 414 | 985 |
| LargeBatch | 134,400 | 78,836 | 59% | 22,073 | 24,467 | 135,270 |
| Telemetry | 51,470 | 36,039 | 70% | 14,388 | 14,390 | 55,466 |
| LogEntry | 1,895 | 1,766 | 93% | 747 | 771 | 1,894 |

Where Protobuf saves bytes: field names become 1-byte tags, integers
become varints, and repeated scalars are packed. Where it doesn't:
string *content* costs the same in both formats — LogEntry is mostly
string bytes, so Protobuf saves only the JSON syntax (7%). Two
compression lessons:

1. gzip closes the gap and sometimes reverses it. Repeated JSON field
   names are exactly what LZ77 eats, so the batch gzips *smaller* than
   Protobuf; telemetry is a tie (14,388 vs 14,390 B) since compressed
   size tracks information entropy, not encoding verbosity. If you
   already compress on the wire, bandwidth alone is a weak argument
   for Protobuf on repetitive/numeric data — but you still pay the
   gzip CPU and the uncompressed size in memory.
2. Don't gzip tiny messages: compressed SmallEvent Protobuf (180 B) is
   larger than raw (155 B); headers and framing dominate.

![Wire size, raw and gzipped](charts/wire-size.svg?v=6)

### CPU — round-trip (marshal + unmarshal), ns/op, lower is better

| Codec | SmallEvent | MediumOrder | LargeBatch | Telemetry | LogEntry |
|---|--:|--:|--:|--:|--:|
| stdjson | 18,974 | 59,305 | 8,113,784 | 3,084,731 | 81,226 |
| jsonv2 | 16,314 | 52,371 | 7,548,283 | 2,749,997 | 68,259 |
| goccy | 7,341 | 21,521 | 3,221,076 | 1,268,144 | 37,529 |
| sonic | 9,237 | 31,647 | 6,469,052 | 1,387,006 | 29,709 |
| segmentio | 15,165 | 36,042 | 6,373,583 | 1,888,883 | 59,864 |
| easyjson | 9,339 | 29,698 | 3,457,270 | 2,281,115 | 39,081 |
| protobuf | 12,299 | 33,564 | 5,574,161 | 219,004 | 64,852 |
| protobuf-arena (exp.) | 15,035 | 36,082 | 5,746,564 | 246,629 | 69,890 |
| vtprotobuf | **3,608** | 12,573 | 1,732,444 | 249,054 | 23,213 |
| protobuf-fast (fork) | 3,746 | **11,959** | **1,513,833** | **205,591** | **18,083** |
| protojson | 44,792 | 169,842 | 26,563,269 | 10,381,801 | 142,593 |

*(Unmarshal-only read-only `hyperpb-go` numbers are shown separately in [Reference: `hyperpb-go`](#reference-hyperpb-go-read-only-dynamic-unmarshal) so its generic-reflection `proto.Marshal` fallback does not distort round-trip comparisons.)*

![Round-trip time by scenario and codec](charts/roundtrip.svg?v=6)

As speedups vs stdlib JSON (round-trip):

| Codec | SmallEvent | MediumOrder | LargeBatch | Telemetry | LogEntry |
|---|--:|--:|--:|--:|--:|
| jsonv2 | 1.2x | 1.1x | 1.1x | 1.1x | 1.2x |
| goccy | 2.6x | 2.8x | 2.5x | 2.4x | 2.2x |
| sonic | 2.1x | 1.9x | 1.3x | 2.2x | 2.7x |
| segmentio | 1.3x | 1.6x | 1.3x | 1.6x | 1.4x |
| easyjson | 2.0x | 2.0x | 2.3x | 1.4x | 2.1x |
| protobuf (official) | 1.5x | 1.8x | 1.5x | 14.1x | 1.3x |
| protobuf-arena (exp.) | 1.3x | 1.6x | 1.4x | 12.5x | 1.2x |
| vtprotobuf | **5.3x** | 4.7x | 4.7x | 12.4x | 3.5x |
| protobuf-fast (fork) | 5.1x | **5.0x** | **5.4x** | **15.0x** | **4.5x** |
| protojson | 0.4x | 0.3x | 0.3x | 0.3x | 0.6x |

Marshal and unmarshal individually (ns/op) — note unmarshal is the
expensive direction for everyone (parsing + allocating the object
graph), roughly 1.7–2× marshal:

| Codec | Marshal: Small / Medium / Batch / Telem. / Log | Unmarshal: Small / Medium / Batch / Telem. / Log |
|---|---|---|
| stdjson | 6,330 / 18,144 / 5,266,667 / 924,834 / 25,648 | 9,716 / 36,930 / 4,993,095 / 2,088,260 / 49,220 |
| jsonv2 | 5,423 / 16,656 / 2,949,941 / 1,007,122 / 20,788 | 8,310 / 31,425 / 4,488,971 / 1,732,911 / 41,307 |
| goccy | 1,954 / 5,752 / 2,283,852 / 726,368 / 10,426 | 3,519 / 12,628 / 1,951,103 / 483,789 / 23,015 |
| sonic | 3,907 / 13,493 / 1,912,448 / 793,123 / 14,618 | 4,534 / 15,041 / 2,477,204 / 532,657 / 14,376 |
| segmentio | 2,675 / 8,405 / 3,788,085 / 850,395 / 18,336 | 11,427 / 23,842 / 5,024,067 / 898,267 / 37,378 |
| easyjson | 3,798 / 9,549 / 869,834 / 828,178 / 15,042 | 5,184 / 17,999 / 2,541,416 / 1,414,794 / 21,647 |
| protobuf | 4,671 / 11,222 / 2,168,777 / 97,606 / 24,310 | 6,644 / 20,141 / 3,270,336 / 112,581 / 38,034 |
| protobuf-arena (exp.) | 5,434 / 12,025 / 1,995,463 / 127,447 / 24,883 | 10,136 / 24,305 / 3,534,496 / 158,414 / 44,321 |
| vtprotobuf | 1,269 / 3,040 / 499,770 / 113,982 / 6,592 | **2,336** / 8,875 / 1,196,603 / 125,703 / 15,661 |
| protobuf-fast (fork) | **1,073 / 2,938 / 360,383 / 71,329 / 5,309** | 2,660 / **7,896 / 1,084,994 / 106,110 / 11,474** |
| hyperpb *(read-only, ref.)* | *6,421 / 22,542 / 4,252,183 / 773,105 / 24,402 (fallback)* | 3,972 / 8,716 / **966,224 / 94,509** / 15,832 |
| hyperpb-arena *(read-only, ref.)* | *n/a (read-only)* | **1,153 / 3,203 / 444,196 / 32,223 / 5,685** |
| protojson | 16,702 / 61,029 / 11,912,875 / 2,671,236 / 56,669 | 24,216 / 100,717 / 12,496,585 / 7,608,957 / 77,556 |

Per-scenario reading:

- **SmallEvent (267 B)** — fixed per-call overhead dominates; per-byte
  efficiency is almost irrelevant. vtprotobuf round-trips in 3.5 µs;
  stdlib JSON needs 19 µs. At this size a Kafka/RPC system doing
  100k round-trips/s spends ~0.35 cores serializing with vtprotobuf vs ~1.9
  cores with stdlib JSON (on this slow CPU; scale down on a server,
  ratio stays).
- **MediumOrder (~1 KB)** — the most common API shape. Official
  protobuf (34 µs) *loses* to goccy JSON (22 µs): the single most
  counter-intuitive result here. vtprotobuf (12 µs) restores the
  expected outcome. Reflection walking nested message descriptors
  costs more than writing the extra JSON bytes.
- **LargeBatch (134 KB)** — everyone is dominated by building 500
  objects. vtprotobuf still leads (1.9 ms vs 3.5 ms goccy, 9.0 ms
  stdlib). Absolute gaps grow linearly with payload — codec choice
  matters *more*, not less, as messages grow.
- **Telemetry (numeric)** — Protobuf's home turf. Official protobuf
  marshals 6,000 scalars in 101 µs (356 MB/s): packed repeated fields
  are bulk-copied. JSON must format/parse 6,000 decimal numbers
  (958 µs marshal, 2.3 ms unmarshal with stdlib). It's the only
  scenario where official protobuf beats vtprotobuf (bulk copy in the
  reflection path vs vtprotobuf's per-element loop).
- **LogEntry (string/map-heavy)** — the narrowest Protobuf win: wire
  is only 7% smaller and string copying dominates both sides. Official
  protobuf (69 µs) loses to sonic (32 µs) and goccy (38 µs); its
  82 marshal allocs for a 20-entry map show in the profile.
  vtprotobuf (25 µs) still wins, but by the smallest margin (3.3×
  vs stdlib).

Concurrency: parallel marshal (`BenchmarkMarshalParallel`, MediumOrder,
4 cores) preserves the ranking — vtprotobuf 1,643 ns/op effective, goccy 2,902, stdlib 10,041 — i.e. all scale sub-linearly; no codec here
has a global-lock cliff.
### Memory — allocations and garbage

![Heap allocations per marshal call](charts/memory-allocs.svg?v=6)

Marshal allocations per call (allocs/op). Two codecs hold a flat line
at 2 regardless of payload size (pre-sized output buffer); the
official protobuf runtime allocates per nested message/map entry:

| Codec | SmallEvent | MediumOrder | LargeBatch | Telemetry | LogEntry |
|---|--:|--:|--:|--:|--:|
| stdjson | 7 | 10 | 2,503 | 2 | 24 |
| jsonv2 | 4 | 4 | 1,003 | 2 | 4 |
| goccy | 2 | 2 | 3 | 2 | 2 |
| sonic | 4 | 4 | 504 | 3 | 4 |
| segmentio | 5 | 8 | 1,502 | 2 | 22 |
| easyjson | 6 | 8 | 18 | 13 | 8 |
| protobuf | 14 | 26 | 6,002 | 2 | 82 |
| protobuf-arena (exp.) | 14 | 26 | 6,002 | 2 | 82 |
| vtprotobuf | 2 | 2 | 2 | 2 | 2 |
| protobuf-fast (fork) | 2 | 2 | 2 | 2 | 2 |
| protojson | 38 | 119 | 14,666 | 4,036 | 154 |

![Heap allocations per unmarshal call](charts/unmarshal-allocs.svg?v=6)

Unmarshal is a different story: allocation *count* is set by the data
model, not the format (LargeBatch ≈ 5,870 allocs everywhere — 500
events, their maps and strings), and bytes allocated are ~1–3× the
wire size for all codecs. The exceptions tell you where each library
burns memory:

- `segmentio` unmarshal allocates 5,192 B to decode a 267 B event and
  2.6 MB for the 134 KB batch (~19× wire) — avoid it on decode-heavy
  map/batch paths (arm64 result; verify on your arch).
- `protobuf` marshal of the batch writes 178 KB of garbage to emit
  79 KB on the wire (6,002 allocs); vtprotobuf writes 82 KB in 2
  allocs, and **0 allocs / 24 B sink overhead with a reused buffer**
  (`BenchmarkMarshalVTReuseBuf`) — the single biggest memory lever in
  this whole study. No JSON library here offers an equivalent
  sized-buffer API.
- Protobuf decoding Telemetry allocates 41 KB (essentially the three
  output slices) vs 103–141 KB for the JSON decoders.

What this costs at rate — heap garbage the GC must reclaim and CPU
spent, per 10,000 round-trips/second (derived from the tables above;
this machine):

| Scenario @10k RT/s | stdjson | goccy | protobuf | vtprotobuf |
|---|---|---|---|---|
| SmallEvent | 9 MB/s, 0.2 cores | 9 MB/s, 0.072 cores | 12 MB/s, 0.12 cores | 8 MB/s, 0.035 cores |
| MediumOrder | 24 MB/s, 0.59 cores | 25 MB/s, 0.22 cores | 31 MB/s, 0.34 cores | 23 MB/s, 0.12 cores |
| LogEntry | 68 MB/s, 0.84 cores | 62 MB/s, 0.38 cores | 85 MB/s, 0.69 cores | 60 MB/s, 0.25 cores |
| Telemetry | 1.99 GB/s, 34 cores | 1.68 GB/s, 14 cores | 0.82 GB/s, 2.5 cores | 0.82 GB/s, 2.6 cores |

(10k RT/s of LargeBatch would need 19–90 cores — that workload is
decode-bound no matter what; budget it as ~270 events/ms/core
round-trip (~390/ms decode-only) with the best codec.)

### How it scales with payload size

- **≤ ~300 B:** constant factors rule. Choose by per-call overhead
  (allocations, reflection setup), not format theory. Codegen wins.
- **~1 KB, object-shaped:** implementation > format. A good JSON
  library beats reflection-based Protobuf; codegen Protobuf beats
  everything.
- **≥ 50 KB or numeric arrays:** per-byte costs rule. JSON's number
  formatting caps it at ~25–95 MB/s here; packed Protobuf runs at
  260–360 MB/s (756 MB/s marshal-only with a reused buffer). Gap widens with size and numeric density.
- **String-dominated at any size:** the formats converge (both are
  mostly `memcpy` of the same bytes); expect ≤ 3× CPU and < 10% size
  difference, and decide on other grounds (schema, readability).

## Experimental: what if Go had arenas?

A separate question from format choice: decode allocates the whole
object graph (5,870 objects for LargeBatch), so would bulk arena
allocation — allocate everything in one region, free it in O(1), give
the GC almost nothing to scan — change the picture? The
[`arena/`](arena/) submodule measures exactly that with
[protobuf-go patched for `GOEXPERIMENT=arenas`](https://github.com/tillknuesting/protobuf/tree/go-arena-experiment/experiments/go-arena)
(`proto.UnmarshalArena` / `proto.MarshalArena`, patched v1.36.12, the
same version as the official codec above). It's a submodule because
the patched runtime shares the official import path; `./arena/setup.sh`
recreates it from the module cache. Theory and full upstream report:
the experiment's [README](https://github.com/tillknuesting/protobuf/blob/go-arena-experiment/experiments/go-arena/README.md).

Unmarshal on this repo's payloads (same binary, heap vs arena;
new arena per decode; decoded data touched before `Free`; raw: [results/arena.txt](results/arena.txt)):

| Scenario | Heap | Heap allocs | Arena/msg | Arena allocs |
|---|--:|--:|--:|--:|
| SmallEvent | 8.6 µs | 30 | 11.1 µs (+28%) | 23 (-23%) |
| MediumOrder | 22.4 µs | 87 | 24.9 µs (+11%) | 48 (-45%) |
| LargeBatch | 3.68 ms | 14,873 | 3.89 ms (+6%) | 10,013 (-33%) |
| Telemetry | 106.6 µs | 5 | 136.7 µs (+28%) | 6 (+20%) |
| LogEntry | 41.7 µs | 180 | 45.1 µs (+8%) | 133 (-26%) |

![Protobuf unmarshal: heap vs arena experiment](charts/arena.svg?v=6)

The magenta **protobuf-arena** entries in the round-trip, speedup and
memory charts above come from this module too (round-trip =
`MarshalArena` + `UnmarshalArena`; timed values are scaled by their in-harness heap
control — see `cmd/charts`).

The demo in one line: **allocations collapse, time does not.** Even
the case built to favour arenas — 1,000 retained MediumOrders the GC
must keep scanning on the heap side — only ties, within noise (22.81 µs/msg arena vs
22.09 µs/msg heap, at 45 vs 87 allocs/msg). Marshal tells the same
story: `MarshalArena` is +4–47% per message, and the
`Size` + `UseCachedSize` preallocation trick the experiment surfaced
— worth −28% on the map-free workload upstream — is a wash on these
map-bearing payloads (10.89 µs vs 10.74 µs). Why, in short (details in
the upstream report): Go's small-object heap path is already cheap for
short-lived decode garbage, tag parsing dominates, arena `Free` pays
`memclr`/`madvise` over MiB-sized chunks, and the biggest allocation
sources here — maps and slice backings in 4 of 5 scenarios — cannot be
arena-allocated at all, capping the removable share at 23–45% outside Telemetry (already at 5 allocs, it gains none).

What "possible if the language were better at this" would actually
require: a bump allocator cheaper than the heap path per object (no
runtime entry + zeroing tax per chunk), coverage for maps and slice
backings, no whole-program build flag, and lifetimes the type system
can check (today every decoded value dies at `Free`, silently). Until
then the practical levers on stock Go remain the ones measured above:
code generation (vtprotobuf), buffer reuse, and schema shape. The
arena proposal itself ([golang/go#51317](https://go.dev/issue/51317))
has been on hold indefinitely since 2023 — this section exists to
show the counterfactual with data, not to recommend it.

```bash
./arena/setup.sh                                     # once: patched protobuf tree
cd arena && GOEXPERIMENT=arenas go test -count=1 .   # correctness
GOEXPERIMENT=arenas go test -run '^$' -bench=. -benchmem ..  # (see Makefile: make arena-bench)
```

## Update: Can a zero-codegen table-driven runtime beat codegen?

A follow-up question from these benchmarks: *is `google.golang.org/protobuf` slow because it avoids per-message codegen (preserving binary size and L1 instruction cache), or because of fixable runtime bottlenecks?*

Profiling official `v1.36.12` showed the latter — including a 2019 `// TODO` in `codec_map.go` leaving `map[string]string` on full `reflect.Value` boxing (~45% of CPU), two-pass forward marshaling (`Size` + `Marshal` iterating maps twice), pointer-chasing metadata with indirect calls per field, and per-string `mallocgc` on Unmarshal.

The **`protobuf-fast`** series in the charts above measures [`tillknuesting/protobuf-go`](https://github.com/tillknuesting/protobuf-go) (raw output: [results/protobuf-fast.txt](results/protobuf-fast.txt), tested on the exact same Raspberry Pi 4 and Go 1.27.4) with **zero per-message codegen**, **100% Proto3 UTF-8 validation**, and **100% `Reset()` compliance**:

![Go Protobuf Showdown: Official vs vtprotobuf vs protobuf-fast + L1i/L2 Cache Thrashing](charts/protobuf-showdown.svg?v=6)

![Official protobuf vs vtprotobuf vs protobuf-fast](charts/protobuf-fast.svg?v=6)

- **Beats `vtprotobuf` codegen on 4 of 5 round-trips** (`MediumOrder` 12.0 vs 12.6 µs, `LargeBatch` 1.51 vs 1.73 ms [**14% faster**], `Telemetry` 206 vs 249 µs [**21% faster**], `LogEntry` 18.1 vs 23.2 µs [**28% faster**]) and ties within 4% on `SmallEvent` while cutting decode allocations **3×–8.6× vs `vtprotobuf`** (**5×–20× vs official `v1.36.12`**).
- **Also accelerates Google's `API_OPAQUE` & `[lazy=true]`** (`LargeBatch` Proxy Pass-Through: **364 µs / 6 allocs** vs Stock Open 5,308 µs [**14.6× faster**] and `vtprotobuf` 1,732 µs [**4.8× faster**]).
- **Verified on cloud x86_64 (GCP `e2-micro`, Intel Xeon 2.20 GHz)** and under **512-message L1i cache stress** (`44.0 KiB` hot VM `.text` vs `vtprotobuf`'s `5.1 MiB` — **119× smaller**, up to **2.96× faster** Marshal and **1.70× faster** Unmarshal once codegen overflows L1i/L2). Full write-up & upstream PRs: [`OPTIMIZATIONS.md`](https://github.com/tillknuesting/protobuf-go/blob/master/OPTIMIZATIONS.md), [protobuf-go #125–#128](https://github.com/protocolbuffers/protobuf-go/pull/128), and Go SwissTable runtime PRs [golang/go#84091](https://github.com/golang/go/pull/84091) / [#84092](https://github.com/golang/go/pull/84092).

## Reference: `hyperpb-go` (read-only dynamic Unmarshal)

[`buf.build/go/hyperpb`](https://github.com/bufbuild/hyperpb-go) (`v0.1.3`) takes the same UPB-style table-driven VM philosophy further in **100% pure Go** by abandoning generated Go structs and Go's garbage collector in favor of a **read-only dynamic `protoreflect.Message`** backed by custom bump-pointer byte arenas and custom arena-allocated SwissTables.

Because `hyperpb` does **not** support message mutation (calling `Set`/`Mutable` panics) and does **not** implement a custom Marshal fast path (`proto.Marshal(*hyperpb.Message)` falls back to generic `protoreflect`: 6.4 µs SmallEvent, 22.5 µs MediumOrder, 4.25 ms LargeBatch, 773 µs Telemetry), we benchmark it strictly as an **Unmarshal reference** in two verified modes alongside the standard codecs:

| Protobuf Unmarshal (ns/op, allocs) | SmallEvent | MediumOrder | LargeBatch | Telemetry | LogEntry |
|---|--:|--:|--:|--:|--:|
| `protobuf` (official v1.36.12) | 6,644 (24) | 20,141 (75) | 3,270,336 (11,873) | 112,581 (5) | 38,034 (140) |
| `vtprotobuf` (codegen, no UTF-8) | 2,336 (12) | 8,875 (51) | 1,196,603 (5,873) | 125,703 (5) | 15,661 (60) |
| `protobuf-fast` *(drop-in structs, UTF-8)* | **2,660 (4)** | **7,896 (10)** | 1,084,994 (1,087) | 106,110 (5) | **11,474 (7)** |
| `hyperpb` *(read-only default, UTF-8)* | 3,972 (5) | 8,716 (6) | **966,224 (16)** | **94,509 (5)** | 15,832 (7) |
| `hyperpb-arena` *(reused `Shared` + alias)* | **1,153 (0)** | **3,203 (0)** | **444,196 (0)** | **32,223 (0)** | **5,685 (0)** |

![Protobuf Unmarshal: drop-in structs vs hyperpb-go](charts/unmarshal-hyperpb.svg?v=7)

Key takeaways from measuring `hyperpb-go` on the exact same payloads and Pi 4 hardware:

1. **In safe, fresh-allocation mode, drop-in `protobuf-fast` beats default `hyperpb` on 3 of 5 scenarios** (`SmallEvent` 1.49× faster, `MediumOrder` 1.10× faster, `LogEntry` 1.38× faster). On `LargeBatch`, `hyperpb` wins (`966 µs` and just **16 allocs** vs `1,085 µs` / `1,087 allocs`) because it packs all 500 maps into its own arena SwissTables instead of allocating 500 Go runtime `map[string]string` objects.
2. **Reusing `hyperpb.Shared` (`Free()` per message) + `WithAllowAlias(true)` unlocks 0 allocs/op** and **1.12 GB/s** on `Telemetry` (zero-copy views over packed scalars and strings). The trade-offs are manual memory lifetimes (decoded messages become invalid on `Free()`), read-only `protoreflect` field access (`msg.Get(fd)`), and no fast Marshal.
3. **Both table-driven VMs crush `vtprotobuf` under L1i cache pressure:** across 512 distinct message types (`benchmarks/icache`, `-cpu=1`), `hyperpb`'s `199 KiB` VM stays nearly flat (`6.34 → 7.27 µs`, overtaking `vtprotobuf` at `N = 128`), `hyperpb-arena` stays at `1.39 → 1.89 µs` (`0 allocs`), and `protobuf-fast` (`44 KiB` VM) beats both `vtprotobuf` and default `hyperpb` at every `N = 1..512` (`4.12 → 6.14 µs`).
4. **Correctness note (`hyperpb v0.1.3`):** we also tested `hyperpb`'s experimental online PGO (`Recompile(profile)`), which failed our `TestReferenceCodecs` `proto.Equal` check on `MediumOrder` and `LogEntry` by prepending empty strings to `repeated string tags` — so only the 100%-passing `hyperpb` and `hyperpb-arena` modes are benchmarked above.

### Update: Forking `hyperpb-go` for Read/Write + Fast Marshal + Tier 3 Typed Handles ([`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go))

A natural follow-up question: *why is `hyperpb-go` read-only, and can we add fast Marshal, full GC-safe mutation, and zero-reflection typed accessors without slowing down its parser?*

Upstream `hyperpb` keeps message slabs pointer-free (`xunsafe.StoreNoWB`, zero GC write barriers) and stores strings/bytes as `zc.Range` offsets into one input buffer. In our fork [`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go) (raw output: [results/hyperpb-rw.txt](results/hyperpb-rw.txt), run on the same Pi 4 & Go 1.27.4 with the exact same `bench/` harness), we added three layers with **0% Unmarshal overhead**:

- **Tier 1 (Single-Pass Backward Marshal):** Precompiled ascending-field `MarshalFields` table + pooled backward encoder wired into `ProtoMethods().Marshal` (`Size == nil`, so standard `proto.Marshal` skips the `Size()` pass automatically), plus `m.Marshal()`, `m.MarshalDeterministic()`, `m.MarshalAppend(dst)`, SWAR copy+UTF-8 validation, and SWAR bitmask iteration in `swiss.Table.All()`.
- **Tier 2 (Full GC-Safe `protoreflect` Mutation):** Bit-63 arena-tagged `zc.Range` (`AllocString`/`AllocBytes` inside `Shared.arena`, 0 GC write barriers), COW `mutableList`, tombstone-deleting (`0x7e`) & resizing `mutableMap`, cross-arena deep-copy `adoptMessage`, and zero-alloc `xprotoreflect` extractors — passing Google's official `prototest.Message` conformance suite across 12 message types (including all 192 map types, groups, extensions, and `FileDescriptorProto`), `proto.Clone`/`proto.Merge`, GC stress, and `-race`.
- **Tier 3 (Zero-Reflection Typed Field Handles & `MustBind[S]`):** Binds compiled byte offsets, presence bits, and storage layouts once at startup into typed Go handles (`ScalarField[T]` including generated enums, `BoolField`, `StringField`, `BytesField`, `MessageField`, list handles, and string/int SwissTable map handles backed by stenciled non-generic `swiss.LookupFuncU64x*` / `DeleteFuncU64x*`). Eliminates `protoreflect.Value` / `&mutableMap` boxing completely — cutting pure field reads **6.4×–7.6×** (`3 → 0 allocs`) and bringing full Read-Modify-Write down to **0 allocs/op**, beating `vtprotobuf` codegen on **both** `SmallEvent` and `LogEntry`!
- **Hardening & Differential Fuzzing:** Enforces explicit 10,000-level recursion limits on `Marshal`, `Initialized`, and `adoptMessage` (cyclic graphs fail cleanly instead of overflowing the stack), strict 2 GiB wire/blob bounds (`vm.Run`, `zc.Alloc*`, `backwardEncoder.grow`), safe zero-value `&Message{}` / uninitialized-handle guards, and passes **72,469 coverage-guided differential fuzz executions** across 8 schema shapes (`FuzzMarshalRoundTrip`, `FuzzTier2MutationDifferential`, `FuzzTier3TypedAccessorsDifferential`), `-tags=debug`, and `-race` with 0 failures.

![Forking hyperpb-go: Read/Write, Fast Marshal & Tier 3 Typed Handles](charts/hyperpb-rw.svg?v=9)

| Marshal (ns/op, allocs) | Stock `hyperpb v0.1.3` fallback | Official `v1.36.12` | `vtprotobuf` (codegen) | `protobuf-fast` (drop-in VM) | `hyperpb-rw` (`m.Marshal()`) | `hyperpb-rw` (`MarshalAppend`) |
|---|--:|--:|--:|--:|--:|--:|
| **SmallEvent** (155 B) | 6,421 | 4,671 (14) | 1,269 (2) | 1,073 (2) | **1,091 (1)** | **840 (0)** |
| **MediumOrder** (481 B) | 22,542 | 11,222 (26) | 3,040 (2) | 2,938 (2) | 3,737 (1) | **2,860 (0)** |
| **LargeBatch** (78,836 B) | 4,252,183 | 2,168,777 (6,002) | 499,770 (2) | **360,383 (2)** | **474,187 (1)** | 422,583 (0) |
| **Telemetry** (36,039 B) | 773,105 | 97,606 (2) | 113,982 (2) | 71,329 (2) | 86,813 (1) | **58,510 (0 · 616 MB/s)** |
| **LogEntry** (1,766 B) | 24,402 | 24,310 (82) | 6,592 (2) | 5,309 (2) | **5,605 (1)** | **3,134 (0 · 564 MB/s)** |

| Full RoundTrip, Read-Modify-Write & FieldRead (ns/op, allocs) | Official `v1.36.12` | `vtprotobuf` (codegen) | `protobuf-fast` (drop-in VM) | `hyperpb-rw` Tier 2 (`protoreflect`) | **`hyperpb-rw` Tier 3 (`MustBind[S]`, 0 allocs)** |
|---|--:|--:|--:|--:|--:|
| **RoundTrip — SmallEvent** | 12,299 | 3,608 (13) | 3,746 (5) | **2,266 (0 · arena)** | — |
| **RoundTrip — MediumOrder** | 33,564 | 12,573 (52) | 11,959 (11) | **6,722 (0 · arena)** | — |
| **RoundTrip — LargeBatch** | 5,574,161 | 1,732,444 (5,874) | 1,513,833 (1,088) | **895,320 (0 · arena)** | — |
| **RoundTrip — Telemetry** | 219,004 | 249,054 (6) | 205,591 (6) | **92,832 (0 · arena)** | — |
| **RoundTrip — LogEntry** | 64,852 | 23,213 (61) | 18,083 (8) | **9,247 (0 · arena)** | — |
| **Read-Modify-Write — SmallEvent** *(mutate string + map upsert)* | 12,759 (41) | 3,232 (12) | — | 3,812 (1 · 49 B) | **2,583 (0 allocs · 1.25× vs vtproto!)** |
| **Read-Modify-Write — LogEntry** *(mutate string + map upsert)* | 63,881 (225) | 22,861 (60) | — | 10,893 (1 · 50 B) | **9,711 (0 allocs · 2.35× vs vtproto!)** |
| **FieldRead — SmallEvent** *(6 fields + 1 map lookup)* | *45.1 ns (Go struct)* | *45.1 ns (Go struct)* | *45.1 ns (Go struct)* | 1,265 (3 · 64 B) | **197.2 (0 allocs · 6.41× vs refl)** |
| **FieldRead — LogEntry** *(6 fields + 1 map lookup)* | *50.6 ns (Go struct)* | *50.6 ns (Go struct)* | *50.6 ns (Go struct)* | 1,431 (3 · 104 B) | **187.8 (0 allocs · 7.62× vs refl)** |

*(Reproduce with `go work` pointing `buf.build/go/hyperpb` at a local clone of `tillknuesting/hyperpb-go` and running `go test -tags=hyperpbrw ./bench -run=^$ -bench=BenchmarkHyperPBRW -benchmem -benchtime=500ms -count=3`.)*

## Decision guide

| Situation | Pick | Why (measured) |
|---|---|---|
| Public/browser-facing HTTP API | JSON (`stdjson` or `goccy`) | debuggability and ecosystem; JSON is the native client format |
| Internal JSON service, want a free 2–3× | `goccy/go-json` | drop-in API, 2.2–2.7× round-trip, 2 marshal allocs |
| Internal RPC/events, CPU-bound | Protobuf + **`vtprotobuf`** or **`protobuf-fast`** | 2× over best JSON, 5× over stdlib; `protobuf-fast` matches/beats `vtprotobuf` with 0 codegen & 119× smaller `.text` |
| Read-only dynamic Protobuf ingestion / validation / transcoding | **`hyperpb-go`** (`buf.build/go/hyperpb`) | pure-Go dynamic TDP VM (`protoreflect`), 0-alloc reused arena decode (1.1 GB/s Telemetry, 444 µs LargeBatch); no mutation or fast Marshal |
| Dynamic read/write Protobuf, enrichment proxies, schema-agnostic gateways | **`hyperpb-rw`** ([`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go)) | same 0-alloc arena VM + 4.4×–13.2× faster single-pass backward Marshal + GC-safe `protoreflect` mutation + Tier 3 `MustBind[S]` zero-reflection typed handles (**0-alloc** Read-Modify-Write beating `vtprotobuf` 1.25× on `SmallEvent` and 2.35× on `LogEntry`; 6.4×–7.6× faster reads than `protoreflect`; hardened & differential-fuzzed across 72k execs) |
| Numeric/telemetry/streaming data | Protobuf (either runtime) | 5–13× over JSON; packed scalars |
| Bandwidth-bound, uncompressed | Protobuf | 50–70% of JSON size on structured data |
| Bandwidth-bound, already gzip/zstd | either | compressed sizes within ~10%, JSON sometimes smaller |
| Logs you must read by eye | JSON | Protobuf saves only 7% here anyway |
| Debugging/printing a proto | `protojson` | correct tool — just never on a hot path (0.3–0.5× stdlib speed) |
| Schema evolution across many services/languages | Protobuf | not a perf argument: field-number discipline, unknown-field tolerance, codegen in every language |

Non-performance factors that usually dominate the format decision:
human readability and `curl`-ability (JSON), schema registry and
backward/forward compatibility discipline (Protobuf), presence
semantics (proto3 zero-value ambiguity vs JSON `null`/absent),
streaming/partial parsing (JSON `Decoder` vs length-delimited proto),
and the build complexity of a `protoc` pipeline.

## Fairness notes & caveats

Choices that **favour JSON** (results are conservative for Protobuf):

1. Enums are numeric in JSON, timestamps are int64 epoch-ms. Typical
   JSON APIs send `"PAID"` and `"2025-01-01T00:00:00Z"`, which are
   larger and slower to parse than what was measured.
2. Telemetry floats are rounded to 3 decimals. Full-precision float64
   JSON (`20.1234567890123`) would be bigger and slower; Protobuf is
   unaffected.
3. No sparse payloads: every field is populated. Protobuf omits
   zero-valued fields on the wire (and JSON here uses no `omitempty`),
   so mostly-empty messages would favour Protobuf more.

Choices/limitations affecting both:

4. Marshal inputs are the *same cached value* each iteration (warm
   encoder caches — realistic for a server encoding the same types,
   flattering to caching libraries on first-sight types). Unmarshal
   always builds fresh values.
5. In-memory `[]byte` only: no sockets, no `json.Decoder` streaming,
   no gRPC framing. Add network/syscall costs equally to both.
6. `sonic` and `segmentio` use architecture-specific acceleration;
   their relative standing on amd64 will differ (sonic in particular
   is usually stronger there). **Re-run on your deployment arch.**
7. One small Arm machine, min-of-3 × ~300 ms cells: ratios are stable,
   but treat any < 20% difference as a tie. `make bench` runs the
   fuller `-count=3 -benchtime=1s` suite for `benchstat`.
8. easyjson runs on an isolated copy of the model
   (`internal/easymodel`): its generated `MarshalJSON` methods would
   otherwise make every other JSON library delegate to it, corrupting
   the comparison.

## Repository layout

```
proto/bench.proto          schema: the 5 scenarios (single source of truth)
gen/pb/                    generated protobuf + vtprotobuf code (committed)
internal/model/            Go structs for JSON, deterministic datasets, ->pb converters
internal/easymodel/        isolated model copy + easyjson generated code
internal/codecs/           scenario x codec registry shared by all harnesses
bench/                     native benchmarks + correctness/size tests
cmd/report/                calibrated runner that emits RESULTS.md
cmd/charts/                renders charts/*.svg from RESULTS.md (stdlib only)
charts/                    generated SVG charts embedded in this README
assets/linkedin/           animated 1200x627 GIF summary + its Pillow generator script
scripts/gen.sh             protoc + plugins + easyjson regeneration
RESULTS.md                 generated tables for the reference machine
results/bench.txt          raw go test -bench output for the reference machine
results/arena.txt         raw arena-experiment benchmark output
arena/                     GOEXPERIMENT=arenas submodule (patched protobuf, see arena/README.md)
```

Library versions are pinned in `go.mod`; the exact set measured is
recorded in the header of [RESULTS.md](RESULTS.md).


