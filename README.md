# JSON vs Protobuf in Go — Comprehensive Benchmark Comparison

Measured comparison of Go JSON and Protobuf serialization — **CPU** (marshal, unmarshal, round-trip, read-modify-write, field reads), **memory** (heap allocations, bytes/op), **L1i/L2 cache scaling**, and **wire size** (raw + gzip) — across **all major approaches** on **5 realistic payloads** (155 B event to 134 KB batch).

> **Reference machine:** Raspberry Pi 4 Model B (4× Arm Cortex-A72), Go 1.27.4, `linux/arm64` (key Protobuf ratios independently verified on GCP `e2-micro` Xeon `x86_64`). Absolute latencies scale down on server CPUs; the *ratios* are the finding. Full tables: [RESULTS.md](RESULTS.md) · Raw output: [results/bench.txt](results/bench.txt), [results/protobuf-fast.txt](results/protobuf-fast.txt), [results/hyperpb-rw.txt](results/hyperpb-rw.txt), [results/icache-all.txt](results/icache-all.txt), [results/cncf-real-world.txt](results/cncf-real-world.txt), [results/arena.txt](results/arena.txt).

---

## TL;DR — Which Solution Should You Use?

| Use Case / Constraint | Best Pick | Measured Highlight | Key Trade-offs |
|---|---|---|---|
| **Public HTTP / browser APIs (JSON)** | **`goccy/go-json`** *(or `sonic` on x86_64)* | **2.2×–2.8×** faster than `encoding/json`, flat **2 marshal allocs/op** (`encoding/json/v2` is only 1.1×–1.2×). | Still 2×–5× slower than fast Protobuf (6×–15× slower on numeric arrays). |
| **Production upstream Protobuf** *(small schema count, zero forks)* | **`vtprotobuf`** *(+ `MarshalToSizedBufferVT` reuse)* | **3.5×–12.4×** vs stdlib JSON; **0 allocs** & ~2× faster Marshal with buffer reuse (`SmallEvent` 661 ns). | Skips Proto3 UTF-8 & `Reset()`; `O(N)` codegen (**5.1 MiB** @ 512 types) thrashes L1i/L2; no `API_OPAQUE`. |
| **Fastest drop-in Go structs** *(large schemas, GC-managed, zero codegen)* | **`protobuf-fast`** ([`tillknuesting/protobuf-go`](https://github.com/tillknuesting/protobuf-go) [`v1.37.0-rc.1.fast.3`](https://github.com/tillknuesting/protobuf-go/releases/tag/v1.37.0-rc.1.fast.3)) | **#1 drop-in struct round-trip in 5/5 payloads** (**4.3×–19.2×** vs stdlib JSON; beats `vtprotobuf` on **10/10** Marshal+Unmarshal & default `hyperpb` on **5/5** Unmarshal); **3.22× faster** than `vtprotobuf` at 256 types (**44.4 KiB** VM `.text`); **1.36×–7.32×** on real CNCF `.pb.go` schemas (**1.47×** vs Envoy `MarshalVTStrict`); **6×–66× fewer decode allocs** (`5,873 → 89`); 100% UTF-8 & `Reset()`. | 1-line `go.mod` `replace` fork (5/5 CI, 1.2M+ fuzz execs; synced w/ upstream `master`; PRs [#125–#128](https://github.com/protocolbuffers/protobuf-go/pull/128)). |
| **Pass-through proxies / routers** *(forward untouched nested messages)* | **`protobuf-fast` + `API_OPAQUE` `[lazy = true]`** | `LargeBatch` Proxy RT: **364 µs / 6 allocs** (**14.6×** vs stock Open, **4.8×** vs `vtprotobuf`, **2.5×** vs full-decode `hyperpb-rw`). | Only wins when callers skip reading nested submessages. |
| **Read-only dynamic ingestion / validation** (`protoreflect`) | **`hyperpb-go`** (`buf.build/go/hyperpb`, reused `Shared` + alias) | **0 allocs/op** decode (**1.15 µs** SmallEvent, **444 µs** LargeBatch, **1.12 GB/s** Telemetry); `O(1)` VM. | Upstream v0.1.3 is read-only (`Set` panics, slow reflection Marshal); manual `Shared.Free()`; avoid v0.1.3 PGO on `repeated string`. |
| **Fastest end-to-end R/W pipeline** *(request-scoped, 0 allocs, zero codegen)* | **`hyperpb-rw`** ([`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go), `Shared` + `MarshalAppend` + `MustBind[S]`) | **#1 overall RoundTrip (1.6×–2.7× vs `vtproto`, 0 allocs)** & **Read-Modify-Write (`SmallEvent` 2.58 µs / 1.25× vs `vtproto`, `LogEntry` 9.71 µs / 2.35× vs `vtproto`, 0 allocs)**; 100% UTF-8; hardened & 72k fuzz execs. | Experimental fork; manual `Shared.Free()` lifetime; typed handles (`f.Page.Get(m)`) instead of Go structs (~4× slower pure in-memory field reads than Go structs). |
| **Avoid on hot paths** | **`protojson`** & stock **`google.golang.org/protobuf`** | `protojson` is **2×–4× slower than stdlib JSON**; stock `protobuf` loses to `goccy` JSON on 4/5 payloads. | Great for debugging/config/cold control planes, not high-RPS data planes. |

---

## Solutions & Payloads Tested

### Codecs (14 variants across JSON, drop-in Protobuf, and dynamic arena Protobuf)

| Codec | Format | Source | Approach | API Model | UTF-8 Validated | Status |
|---|---|---|---|---|---|---|
| `stdjson` | JSON | `encoding/json` | reflection | Go structs | yes | stdlib |
| `jsonv2` | JSON | `encoding/json/v2` (Go 1.27) | reflection (v2) | Go structs | yes | stdlib |
| `goccy` | JSON | `github.com/goccy/go-json` v0.12.0 | cached encoders | Go structs | yes | upstream |
| `sonic` | JSON | `github.com/bytedance/sonic` v1.15.5 | JIT / asm | Go structs | yes | upstream |
| `segmentio` | JSON | `github.com/segmentio/encoding/json` v0.5.4 | reflection + asm | Go structs | yes | upstream |
| `easyjson` | JSON | `github.com/mailru/easyjson` v0.9.2 | codegen | Go structs | yes | upstream |
| `protojson` | JSON | `google.golang.org/protobuf/encoding/protojson` | reflection | Proto structs | yes | upstream |
| `protobuf` | Protobuf | `google.golang.org/protobuf` v1.36.12 | reflection / table | Go structs | yes | upstream |
| `protobuf-arena` | Protobuf | patched v1.36.12 + `GOEXPERIMENT=arenas` | reflection + arena | Go structs | yes | experimental |
| `vtprotobuf` | Protobuf | `github.com/planetscale/vtprotobuf` v0.6.0 | per-type codegen | Go structs | **no** | upstream |
| `protobuf-fast` | Protobuf | [`tillknuesting/protobuf-go`](https://github.com/tillknuesting/protobuf-go) | 8B noscan opcode VM + SwissTable slabs + single-write backward marshal | Go structs (drop-in) | yes | fork / PRs |
| `hyperpb` / `hyperpb-arena` | Protobuf | `buf.build/go/hyperpb` v0.1.3 | TDP VM + custom bump arena | `protoreflect` (read-only) | yes | upstream v0.1.3 |
| `hyperpb-rw` / `hyperpb-rw-arena` | Protobuf | [`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go) | TDP VM + backward marshal + bit-63 arena mutation + `MustBind[S]` | `protoreflect` + typed handles (R/W) | yes | experimental fork |

*Excluded: unmaintained `gogo/protobuf` & `json-iterator`, and `golang/protobuf` v1 (thin wrapper over official v2).*

### Payloads (5 — identical logical data in `proto/bench.proto` and `internal/model/`)

| Scenario | Shape | JSON Wire | Protobuf Wire | Proto / JSON |
|---|---|--:|--:|--:|
| **`SmallEvent`** | Analytics/Kafka event: 10 fields, 3-entry map | 267 B | 155 B | 58% |
| **`MediumOrder`** | Nested REST order: customer, address, 5 line items, map, tags | 968 B | 481 B | 50% |
| **`LargeBatch`** | Bulk API: 500 × `SmallEvent` | 134,400 B | 78,836 B | 59% |
| **`Telemetry`** | IoT time series: 2,000 `float64` + 2,000 `int64` + 2,000 `float32` | 51,470 B | 36,039 B | 70% |
| **`LogEntry`** | Structured log: long strings, stack trace, 20-entry map, tags | 1,895 B | 1,766 B | 93% |

---

## Overall Comparison: All Solutions Side-by-Side

![Round-trip speedup vs stdlib JSON](charts/speedup.svg?v=9)

### Round-Trip Latency (Marshal + Unmarshal, ns/op — lower is better)

| Solution | SmallEvent | MediumOrder | LargeBatch | Telemetry | LogEntry | Speedup vs `stdjson` |
|---|--:|--:|--:|--:|--:|--:|
| `stdjson` | 18,974 | 59,305 | 8,113,784 | 3,084,731 | 81,226 | 1.0× |
| `jsonv2` | 16,314 | 52,371 | 7,548,283 | 2,749,997 | 68,259 | 1.1×–1.2× |
| `goccy` *(fastest JSON)* | 7,341 | 21,521 | 3,221,076 | 1,268,144 | 37,529 | 2.2×–2.8× |
| `sonic` | 9,237 | 31,647 | 6,469,052 | 1,387,006 | 29,709 | 1.3×–2.7× |
| `segmentio` | 15,165 | 36,042 | 6,373,583 | 1,888,883 | 59,864 | 1.3×–1.6× |
| `easyjson` | 9,339 | 29,698 | 3,457,270 | 2,281,115 | 39,081 | 1.4×–2.3× |
| `protojson` | 44,792 | 169,842 | 26,563,269 | 10,381,801 | 142,593 | 0.3×–0.6× |
| `protobuf` *(official v1.36.12)* | 12,299 | 33,564 | 5,574,161 | 219,004 | 64,852 | 1.3×–14.1× |
| `protobuf-arena` *(exp.)* | 15,035 | 36,082 | 5,746,564 | 246,629 | 69,890 | 1.2×–12.5× |
| `vtprotobuf` *(codegen)* | 3,608 | 12,573 | 1,732,444 | 249,054 | 23,213 | 3.5×–12.4× |
| **`protobuf-fast`** *(drop-in VM)* | 3,344 | 11,862 | 1,170,752 | 160,550 | 18,848 | **4.3×–19.2×** |
| `hyperpb-rw` *(fresh alloc)* | 6,614 | 14,038 | 1,500,603 | 224,410 | 24,307 | 2.9×–13.7× |
| **`hyperpb-rw-arena`** *(0 allocs)* | **2,266** | **6,722** | **895,320** | **92,832** | **9,247** | **8.4×–33.2×** |

![Round-trip time by scenario and codec](charts/roundtrip.svg?v=8)

### Marshal & Unmarshal Separately (ns/op — lower is better)

| Solution | Marshal: Small / Med / Batch / Telem / Log | Unmarshal: Small / Med / Batch / Telem / Log |
|---|---|---|
| `stdjson` | 6,330 / 18,144 / 5,266,667 / 924,834 / 25,648 | 9,716 / 36,930 / 4,993,095 / 2,088,260 / 49,220 |
| `jsonv2` | 5,423 / 16,656 / 2,949,941 / 1,007,122 / 20,788 | 8,310 / 31,425 / 4,488,971 / 1,732,911 / 41,307 |
| `goccy` | 1,954 / 5,752 / 2,283,852 / 726,368 / 10,426 | 3,519 / 12,628 / 1,951,103 / 483,789 / 23,015 |
| `sonic` | 3,907 / 13,493 / 1,912,448 / 793,123 / 14,618 | 4,534 / 15,041 / 2,477,204 / 532,657 / 14,376 |
| `segmentio` | 2,675 / 8,405 / 3,788,085 / 850,395 / 18,336 | 11,427 / 23,842 / 5,024,067 / 898,267 / 37,378 |
| `easyjson` | 3,798 / 9,549 / 869,834 / 828,178 / 15,042 | 5,184 / 17,999 / 2,541,416 / 1,414,794 / 21,647 |
| `protojson` | 16,702 / 61,029 / 11,912,875 / 2,671,236 / 56,669 | 24,216 / 100,717 / 12,496,585 / 7,608,957 / 77,556 |
| `protobuf` *(official)* | 4,671 / 11,222 / 2,168,777 / 97,606 / 24,310 | 6,644 / 20,141 / 3,270,336 / 112,581 / 38,034 |
| `vtprotobuf` *(codegen)* | 1,269 / 3,040 / 499,770 / 113,982 / 6,592 | 2,336 / 8,875 / 1,196,603 / 125,703 / 15,661 |
| **`protobuf-fast`** *(drop-in)* | **920 / 2,644 / 287,835 / 73,963 / 5,613** | **2,337 / 8,646 / 908,651 / 70,030 / 11,720** |
| `hyperpb` *(v0.1.3, read-only)* | *6,421 / 22,542 / 4,252,183 / 773,105 / 24,402 (fallback)* | 3,972 / 8,716 / 966,224 / 94,509 / 15,832 |
| `hyperpb-arena` *(v0.1.3)* | *n/a (read-only)* | 1,153 / 3,203 / 444,196 / 32,223 / 5,685 |
| `hyperpb-rw` (`m.Marshal`) | 1,091 / 3,737 / 474,187 / 86,813 / 5,605 | 5,036 / 9,831 / 882,374 / 104,253 / 16,647 |
| **`hyperpb-rw-arena` + `Append`** | **840 / 2,860 / 422,583 / 58,510 / 3,134** *(0 allocs)* | **1,140 / 3,222 / 450,555 / 32,276 / 5,753** *(0 allocs)* |

*Parallel marshal (`MediumOrder`, 4 cores) preserves the ranking (`vtprotobuf` 1,643 ns, `goccy` 2,902 ns, `stdjson` 10,041 ns) with no lock contention. With a caller-reused output buffer (`MarshalToSizedBufferVT`), `vtprotobuf` drops to 0 allocs and ~661 ns on `SmallEvent`.*

### Core Takeaways
1. **"Protobuf is faster than JSON" depends on the runtime:** official `google.golang.org/protobuf` loses to `goccy` JSON on 4 of 5 payloads (`MediumOrder`: 33.6 vs 21.5 µs) because of reflective `map[string]string` boxing, two-pass marshaling, and per-string allocations.
2. **Numeric arrays are Protobuf's blowout:** `Telemetry` (6,000 floats/ints) is **12×–33× faster** than stdlib JSON because packed binary scalars skip decimal formatting/parsing (hitting **1.12 GB/s** zero-copy decode in `hyperpb-arena`).
3. **Strings narrow the gap:** on `LogEntry`, Protobuf is only 7% smaller raw and both formats are `memcpy`-bound — fast Protobuf still wins by 2×–4× over fast JSON.

---

## L1i / L2 Cache Thrashing Across All 11 Libraries (`N = 1 → 512` Distinct Types)

Single-type microbenchmarks hide instruction-cache and per-type-metadata scaling. In [`icache/`](icache/), we generate **512 distinct message types** (`Msg000`–`Msg511`, 12 identical fields including `map<string,string>` & `[]string`) across isolated `pb` (`protoc-gen-go` + `vtprotobuf`), `model` (plain structs), and `easymodel` (`easyjson`) packages, warm every codec's caches, and randomly cycle `N = 1, 8, 16, 32, 64, 128, 256, 512` types on 1 core (Pi 4 Cortex-A72: **48 KiB L1i**, **1 MiB L2**):

![L1i / L2 Cache Thrashing Across All 11 Go JSON & Protobuf Libraries](charts/icache-all.svg?v=2)

| Library (1 core, ns/op) | Marshal `N = 1` | Marshal `N = 512` | Marshal 512/1× | Unmarshal `N = 1` | Unmarshal `N = 512` | Unmarshal 512/1× |
|---|--:|--:|--:|--:|--:|--:|
| **`hyperpb-rw-append` / `hp-arena`** *(0 allocs)* | **1,051** | **1,986** | 1.89× | **1,405** | **1,916** | 1.36× |
| **`protobuf-fast`** *(drop-in VM, 44.4 KiB `.text`)* | 1,380 | **2,366** | 1.71× | 4,123 | **5,299** | 1.29× |
| **`hyperpb-rw` / `hyperpb`** *(fresh alloc VM)* | 1,686 | **3,167** | 1.88× | 6,930 | 7,951 | **1.15×** |
| `goccy` *(JSON, per-type bytecode)* | 3,041 | 5,571 | 1.83× | 5,798 | 12,393 | **2.14×** |
| `segmentio` *(JSON)* | 3,700 | 6,027 | 1.63× | 19,865 | 20,944 | 1.05× |
| `vtprotobuf` *(Protobuf codegen, 5.1 MiB `.text`)* | 1,700 | **6,739** | **3.96×** | 4,803 | **10,137** | **2.11×** |
| `sonic` *(JSON)* | 6,274 | 7,349 | 1.17× | 7,591 | 10,076 | 1.33× |
| `protobuf` *(official v1.36.12)* | 6,905 | 8,282 | 1.20× | 9,109 | 14,030 | 1.54× |
| `easyjson` *(JSON codegen, 2.6 MB src)* | 6,390 | 8,579 | 1.34× | 7,389 | 11,957 | **1.62×** |
| `jsonv2` *(JSON stdlib v2)* | 6,781 | 8,912 | 1.31× | 10,997 | 14,863 | 1.35× |
| `stdjson` *(JSON stdlib)* | 7,422 | 9,741 | 1.31× | 13,710 | 16,535 | 1.21× |

- **Two JSON libraries overtake `vtprotobuf` codegen on Marshal at `N = 512`:** `vtprotobuf` explodes **4.0×** (`1.70 → 6.74 µs`) as its 5.1 MiB generated `.text` overflows L1i and L2 — falling behind **both `goccy` (5.57 µs) and `segmentio` (6.03 µs)** JSON!
- **`sonic` JSON overtakes both `vtprotobuf` and `goccy` on Unmarshal at `N = 512`:** `vtprotobuf` climbs to **`10.14 µs`** and `goccy`'s per-type compiled decoder state climbs **2.14×** (`5.80 → 12.39 µs`), letting `sonic` (`10.08 µs`) pass both!
- **`O(1)` Protobuf VMs stay immune:** at `N = 512`, `hyperpb-rw-append` (**1.99 µs**, 3.4× vs `vtproto`), `protobuf-fast` (**2.37 µs** Marshal — beating `hyperpb-rw`'s `3.17 µs` — and **5.30 µs / 3 allocs** Unmarshal, **2.85× / 1.91×** vs `vtproto`), and `hyperpb-arena` (**1.92 µs**, 5.4× vs `vtproto`) stay fast across all 512 types.

---

## Protobuf Deep Dive: Codegen vs Table-Driven VMs vs Custom Arenas

### 1. Drop-in Go Structs & the L1i Cache Cliff (`protobuf-fast` vs `vtprotobuf`)

Replacing `google.golang.org/protobuf`'s reflection map coder (an unresolved 2019 `// TODO`), pointer-chasing field table, and two-pass marshaler with an **8-byte `noscan` `fastOpWord` (`[]uint64`) opcode VM** + Go 1.26–1.27 SwissTable direct scanners & single-alloc map slabs + single-write `wireSizeHint` backward marshaler + stack `decodeArena` + SWAR UTF-8 ([`tillknuesting/protobuf-go`](https://github.com/tillknuesting/protobuf-go) `v1.37.0-rc.1.fast.3`) proves **you do not need per-message codegen to beat codegen**:

![Go Protobuf Showdown: Official vs vtprotobuf vs protobuf-fast + L1i/L2 Cache Thrashing](charts/protobuf-showdown.svg?v=7)

- **Beats `vtprotobuf` on all 5 of 5 single-type round-trips** (and **5/5 Marshals**, up to **1.74× faster** on `LargeBatch` Marshal and **1.80× faster** on `Telemetry` Unmarshal at **515 MB/s**) while keeping 100% Proto2/Proto3/Editions UTF-8 validation & `Reset()` and cutting decode allocs **6×–66× vs `vtprotobuf`** (`LargeBatch` `5,873 → 89`; **133× fewer vs official** `11,873 → 89`).
- **Immune to L1i/L2 & L1d cache thrashing:** across 512 distinct message types (`icache/`, `-cpu=1`), `vtprotobuf` emits **5.1 MiB** of generated `.text` and stalls past L1i/L2, whereas `protobuf-fast`'s **44.4 KiB** `O(1)` VM (`17.0 KiB` Marshal + `27.4 KiB` Unmarshal) and **18.4 KiB** `noscan` op table stay cache-hot (**3.22× faster** Marshal, **2.07× faster** Unmarshal at `N = 256` with **3 allocs/op** vs 19).
- **Accelerates Google's `API_OPAQUE` & `[lazy = true]`:** `LargeBatch` proxy pass-through drops to **364 µs / 6 allocs** (**14.6×** vs stock Open, **4.8×** vs `vtprotobuf`). Verified on both Pi 4 ARM64 and GCP `e2-micro` x86_64.

### 2. Pure-Go Custom Arenas: `hyperpb-go` (Read-Only) vs `hyperpb-rw` (Read/Write + Typed Handles)

`buf.build/go/hyperpb` (`v0.1.3`) pushes table-driven parsing even further by packing messages and custom SwissTable maps into pointer-free bump arenas (`0 allocs/op` when reusing `hyperpb.Shared` + `WithAllowAlias(true)`).

![Protobuf Unmarshal: drop-in structs vs hyperpb-go](charts/unmarshal-hyperpb.svg?v=8)

- In **safe fresh-alloc Unmarshal**, drop-in `protobuf-fast` (`v1.37.0-rc.1.fast.3`) now beats default `hyperpb` on **all 5 of 5 payloads** (`SmallEvent` **1.70×**, `MediumOrder` **1.01×**, `LargeBatch` **1.06×** via single-alloc SwissTable map slabs, `Telemetry` **1.35×** at `515 MB/s`, `LogEntry` **1.35×**), while `hyperpb-arena` (`0 allocs`, manual `Shared.Free()` + alias) defines the raw arena ceiling (`444 µs` `LargeBatch`, **1.12 GB/s** `Telemetry`).
- Upstream `hyperpb` is read-only (`Set`/`Mutable` panic, `proto.Marshal` falls back to generic `protoreflect`) because its slabs skip GC write barriers (`xunsafe.StoreNoWB`).

In our fork **[`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go) (`hyperpb-rw`)**, we added three layers with **0% Unmarshal overhead** — plus recursion/2 GiB bounds hardening verified across **72,469 coverage-guided differential fuzz executions**, `-tags=debug`, `-race`, and Google's `prototest.Message` suite (12 types):

1. **Tier 1 (Single-Pass Backward Marshal):** `m.Marshal()`, `m.MarshalDeterministic()`, 0-alloc `m.MarshalAppend(dst)`, and `ProtoMethods().Marshal` (`Size == nil`) — **4.4×–13.2× faster** than upstream v0.1.3's fallback.
2. **Tier 2 (GC-Safe `protoreflect` Mutation):** Bit-63 arena-tagged `zc.Range` (0 GC write barriers), COW lists, tombstone-deleting (`0x7e`) & resizing SwissTable maps, and cross-arena `adoptMessage`.
3. **Tier 3 (Zero-Reflection Typed Handles & `MustBind[S]`):** Binds field offsets once at startup (`ScalarField[T]`, `StringField`, `StringStringMapField`, etc. with stenciled non-generic SwissTable lookups) — eliminating `protoreflect` boxing so full **Read-Modify-Write** runs at **0 allocs/op** and beats `vtprotobuf` on **both** `SmallEvent` and `LogEntry`!

![Forking hyperpb-go: Read/Write, Fast Marshal & Tier 3 Typed Handles](charts/hyperpb-rw.svg?v=10)

| Read-Modify-Write & FieldRead (ns/op, allocs) | Official `v1.36.12` | `vtprotobuf` (codegen) | `hyperpb-rw` Tier 2 (`protoreflect`) | **`hyperpb-rw` Tier 3 (`MustBind[S]`)** |
|---|--:|--:|--:|--:|
| **RMW — `SmallEvent`** *(Unmarshal → mutate string + map upsert → Marshal)* | 12,759 (41) | 3,232 (12) | 3,812 (1 · 49 B) | **2,583 (0 allocs · 1.25× vs vtproto)** |
| **RMW — `LogEntry`** *(Unmarshal → mutate string + map upsert → Marshal)* | 63,881 (225) | 22,861 (60) | 10,893 (1 · 50 B) | **9,711 (0 allocs · 2.35× vs vtproto)** |
| **FieldRead — `SmallEvent`** *(6 fields + 1 map lookup)* | *45.1 (Go struct)* | *45.1 (Go struct)* | 1,265 (3 · 64 B) | **197.2 (0 allocs · 6.41× vs refl)** |
| **FieldRead — `LogEntry`** *(6 fields + 1 map lookup)* | *50.6 (Go struct)* | *50.6 (Go struct)* | 1,431 (3 · 104 B) | **187.8 (0 allocs · 7.62× vs refl)** |

### 3. Counterfactual: What About Go's `GOEXPERIMENT=arenas`?

The [`arena/`](arena/) submodule benchmarks official `protobuf-go` patched for `GOEXPERIMENT=arenas` (`results/arena.txt`): **allocations drop 23–45%, but latency gets 6–28% *slower*** (`SmallEvent` 8.6 → 11.1 µs, `LargeBatch` 3.68 → 3.89 ms). Why? Standard Go `map`s and slice backings cannot be arena-allocated, while `arena.Free` pays MiB-chunk zeroing/`madvise` overhead — which is exactly why `hyperpb`'s custom pointer-free slabs + arena SwissTables succeed where stdlib arenas stalled.

![Protobuf unmarshal: heap vs arena experiment](charts/arena.svg?v=6)

---

## Real-World CNCF Production Validation (`Envoy`, `containerd`, `OpenTelemetry`, `etcd`, `Cilium`, `Prometheus`)

To test whether a 1-line `go.mod` `replace` ([`v1.37.0-rc.1.fast.3`](https://github.com/tillknuesting/protobuf-go/releases/tag/v1.37.0-rc.1.fast.3), zero repo edits) holds up outside synthetic schemas, we benchmarked six flagship CNCF Go codebases/schemas (`google.golang.org/protobuf` Proto2 & Proto3 `.pb.go` types — plus Envoy's built-in `vtprotobuf` `MarshalVTStrict`) on **both** pure-wire serialization **and** unmodified upstream built-in benchmark suites ([`results/cncf-real-world.txt`](results/cncf-real-world.txt)):

![Real-World CNCF Production Workloads: Stock v1.36.12 vs protobuf-fast](charts/cncf-real-world.svg?v=2)

| CNCF Project & Real Workload (`-cpu=1`, median of 3) | Stock `v1.36.12` | **`protobuf-fast` (`v1.37.0-rc.1.fast.3`)** | Speedup | Allocs (`S → F`) |
|---|--:|--:|--:|--:|
| **`envoy` xDS** `ClusterLoadAssignment` *(64 LbEndpoints + `map<*Struct>`)* — **Marshal** | 589.0 µs *(VT: 118.7 µs)* | **80.5 µs** | **7.32×** *(**1.47× vs VT**)* | **481 → 1** |
| **`envoy` xDS** `ClusterLoadAssignment` *(64 LbEndpoints + `map<*Struct>`)* — **Unmarshal** | 924.5 µs | **365.9 µs** | **2.53×** | **2,017 → 50** |
| **`containerd`** `ListContainersResponse` *(50 CRI containers)* — **Marshal / Unmarshal** | 649.7 / 978.3 µs | **141.0 / 347.2 µs** | **4.61× / 2.82×** | **1,401 → 1** / **2,858 → 174** |
| **`otel-go`** `ExportTraceServiceRequest` *(Spans + `AnyValue` `oneof`)* — **Marshal / Unmarshal** | 274.9 / 647.6 µs | **74.0 / 331.3 µs** | **3.71× / 1.95×** | **1,545 → 72** |
| **`otel-go`** `ExportLogsServiceRequest` *(Records + `AnyValue` `oneof`)* — **Marshal / Unmarshal** | 197.5 / 474.8 µs | **55.5 / 248.0 µs** | **3.56× / 1.91×** | **1,138 → 66** |
| **`otel-go`** `ExportMetricsServiceRequest` *(`Sum` + `Histogram` `oneof`)* — **Marshal / Unmarshal** | 141.0 / 346.1 µs | **41.1 / 195.7 µs** | **3.43× / 1.77×** | **827 → 57** |
| **`etcd`** `TxnRequest` *(Compare + `oneof` ops)* / `RangeResponse` *(100 KVs)* | 31.0 µs M / 120.4 µs U | **12.4 µs M / 88.4 µs U** | **2.51× / 1.36×** | **1 → 0** / **201 → 8** |
| **`cilium`** Hubble `flow.Flow` *(L3/L4 `oneof`)* — **Marshal / Unmarshal** | 9.37 / 22.06 µs | **5.22 / 15.79 µs** | **1.79× / 1.40×** | **58 → 19** |
| **`prometheus`** `MetricFamily` *(Proto2 `*T` presence pointers + histograms)* — **Marshal / Unmarshal** | 145.4 / 560.0 µs | **82.2 / 324.2 µs** | **1.77× / 1.73×** | **2,156 → 101** |
| *Built-in e2e:* **`otel-go`** `otlploghttp/BenchmarkExporterExportLogs` *(HTTP + OTLP)* | 700.4 µs | **551.8 µs** | **1.27×** | **562 → 304** |
| *Built-in e2e:* **`etcd`** `mvcc/BenchmarkStoreRangeKey100` *(full BoltDB + MVCC)* | 398.1 µs | **343.3 µs** | **1.16×** | 719 → 719 |
| *Built-in e2e:* **`etcd`** `txn/BenchmarkRange` *(1k keys desc, BoltDB + sort)* | 3.73 ms | **3.33 ms** | **1.12×** | 7,034 → 7,034 |
| *Built-in e2e:* **`otel-go`** `otlpmetrichttp/BenchmarkExporterExportMetrics` *(HTTP)* | 561.4 µs | **504.9 µs** | **1.11×** | **454 → 411** |
| *Built-in e2e:* **`etcd`** `wal/BenchmarkWrite100EntryBatch1000` *(Raft WAL + CRC32)* | 2.42 µs | **2.25 µs** | **1.08×** | 4 → 4 |

*(Amdahl's Law reality check: `cilium`'s `BenchmarkIdentityUpdateToXDSServer` and `containerd`'s 64 MiB raw blob `BenchmarkRead` each move **1.02×** because ~95%+ of runtime is spent in policy calculation or raw `memcpy`/HTTP2 framing rather than Protobuf.)*

### Why Real CNCF Schemas Mattered: `fast.1 → fast.2 → fast.3`

Running unmodified CNCF schemas drove three successive architectural breakthroughs (`v1.37.0-rc.1.fast.1 → fast.2 → fast.3`, verified across **1,200,000+ differential fuzz executions**, `-race`, `-d=checkptr`, and 5/5 green CI):

![Real-World CNCF Evolution: fast.1 -> fast.2 -> fast.3](charts/cncf-debug-story.svg?v=2)

1. **`fast.1 → fast.2` (`oneof` double-marshal fix):** `cilium` `flow.Flow` (`Layer4` `oneof`) and OTLP (`AnyValue` `oneof`) aborted `marshalBackward` halfway and redid full 2-pass marshaling (`flow.Flow` Marshal was `0.84×`). Writing `opFallback` children in-place into `buf[pos:pos:pos+sz]` (`MarshalUseCachedSize`) flipped `flow.Flow` to **1.79×** and `containerd` to **4.61×**.
2. **`fast.1 → fast.2` (adaptive `decodeArena` slabs):** Fixed `[16]T`/`[32]T` tail slabs bloated small multi-type payloads (`otlpmetrichttp` `+40% B/op`). Tail-aware `refillStructSlab(count-k)`, progressive `16 → 32 → 64` slice slabs, and skipping slabs on `< 512 B` submessages eliminated the bloat (**1.11×** `otlpmetrichttp`, **1.40×** `flow.Flow`).
3. **`fast.2 → fast.3` (8-byte `noscan` VM + inline `oneof` / Proto2 `*T` / SwissTable map slabs):** Replacing `opFallback` completely with inline `opOneofField`, Proto2/`optional` `*T` pointer slabs, `map<string, *Message>` direct SwissTable scanners, single-write `wireSizeHint` + `marshalSlabPool`, and stack-allocated `decodeArena` (`≤ 8 KiB`) pushed OTLP Traces/Logs/Metrics Marshal to **3.43×–3.71×**, Envoy `ClusterLoadAssignment` Marshal to **7.32×** (**1.47× faster** than `MarshalVTStrict`), and slashed CNCF Unmarshal allocations by **14×–40×** (`Envoy` `2,017 → 50`, `OTel Traces` `1,545 → 72`, `Prometheus` `2,156 → 101`, `etcd Range` `201 → 8`).

---

## Memory & Wire Size

### Heap Allocations

![Heap allocations per marshal call](charts/memory-allocs.svg?v=8)

![Heap allocations per unmarshal call](charts/unmarshal-allocs.svg?v=7)

- **Marshal:** `goccy`, `vtprotobuf`, and `protobuf-fast` hold a flat **1–2 allocs/op** at every payload size (and **0 allocs/op** with `vtprotobuf`'s `MarshalToSizedBufferVT` or `hyperpb-rw`'s `MarshalAppend`), whereas official `protobuf` allocates per nested message/map entry (**6,002 allocs** on `LargeBatch`).
- **Unmarshal:** standard decoders allocate the object graph (~5,870 allocs on `LargeBatch` in JSON & `vtprotobuf`; 11,873 in official `protobuf`; avoid `segmentio` on map-heavy decode — ~19× wire overhead). Single-alloc SwissTable map slabs + stack string/struct slabs (`protobuf-fast`: **`89 allocs`** on `LargeBatch`, **`2 allocs`** on `SmallEvent`) and custom arena maps (`hyperpb`: **16 allocs**, `hyperpb-arena`: **0 allocs**) break through that floor.

### Wire Size (Raw vs Gzip)

| Scenario | JSON B | Protobuf B | Proto / JSON | JSON gzip B | Proto gzip B | ProtoJSON B |
|---|--:|--:|--:|--:|--:|--:|
| `SmallEvent` | 267 | 155 | 58% | 217 | 180 | 274 |
| `MediumOrder` | 968 | 481 | 50% | 515 | 414 | 985 |
| `LargeBatch` | 134,400 | 78,836 | 59% | **22,073** | 24,467 | 135,270 |
| `Telemetry` | 51,470 | 36,039 | 70% | 14,388 | 14,390 | 55,466 |
| `LogEntry` | 1,895 | 1,766 | 93% | 747 | 771 | 1,894 |

![Wire size, raw and gzipped](charts/wire-size.svg?v=6)

Protobuf is **50–93% of JSON raw**, but **gzip largely erases the gap** (and reverses it on `LargeBatch`: repeated JSON keys compress away under LZ77). Don't gzip tiny payloads — gzipped `SmallEvent` Protobuf (180 B) is larger than raw (155 B).

---

## Reproduce & Fairness Notes

```bash
go test ./... -count=1                                          # 45 round-trips + interop + hyperpb tests
go run ./cmd/report -out RESULTS.md                             # regenerate aggregated RESULTS.md
go run ./cmd/charts                                             # regenerate charts/*.svg (stdlib only)
go test ./bench/ -bench=. -benchmem -benchtime=1s -count=3      # full native benchmarks (or: make bench)
go test ./bench/ -run TestWireSizes -v                          # wire sizes (raw + gzip)
```

- **Reproduce `hyperpb-rw` (Tiers 1–3):** point `buf.build/go/hyperpb` at a local clone of [`tillknuesting/hyperpb-go`](https://github.com/tillknuesting/hyperpb-go) via `go.work` and run:
  ```bash
  go test -tags=hyperpbrw ./bench -run=^$ -bench=BenchmarkHyperPBRW -benchmem -benchtime=500ms -count=3
  ```
- **Reproduce `icache/` (512-type L1i thrashing across all 11 libraries):**
  ```bash
  cd icache && go run ./cmd/gen && go test -run=^$ -bench=. -benchmem -benchtime=350ms -cpu=1 .
  ```
- **Reproduce `GOEXPERIMENT=arenas`:** `./arena/setup.sh && make arena-bench`.
- **Fairness notes:** JSON uses numeric enums and `int64` epoch-ms (conservative in JSON's favour); `Telemetry` floats are rounded to 3 decimals; `easyjson` runs on an isolated model (`internal/easymodel`) so its `MarshalJSON` methods don't hijack other JSON codecs; in-memory `[]byte` only (no sockets/gRPC framing); `sonic`/`segmentio` vary by CPU arch — always re-run on your deployment hardware.

<details>
<summary>Repository layout</summary>

```text
proto/bench.proto          schema: the 5 scenarios (single source of truth)
gen/pb/                    generated protobuf + vtprotobuf code (committed)
internal/model/            Go structs for JSON, deterministic datasets, ->pb converters
internal/easymodel/        isolated model copy + easyjson generated code
internal/codecs/           shared scenario x codec registry (+ -tags=hyperpbrw Tier 3 hooks)
bench/                     native benchmarks + correctness/interop/wire-size tests
cmd/report/                calibrated runner that emits RESULTS.md
cmd/charts/                pure-Go SVG chart generator (charts/*.svg)
results/                   raw go test -bench outputs (bench, protobuf-fast, hyperpb-rw, icache-all, arena)
icache/                    512-distinct-type L1i/L2 cache-thrashing benchmark suite across all 11 libs
arena/                     GOEXPERIMENT=arenas submodule
```

</details>
