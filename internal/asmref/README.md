# asmref

A generated, flattened instruction reference for hover tooltips. `table.json.gz`
(gzip-compressed JSON) is embedded at build time and looked up by ISA and mnemonic via
`asmref.Lookup`.

The table holds the factual "API" — brief title, description, syntax forms and
per-operand meanings — plus x86 per-microarchitecture performance data (uops,
ports, latency, throughput). Bit encodings and execution pseudocode are dropped.
The Go-pseudocode effects shown in tooltips come from `internal/asmhelp`, not
from here; `asmref` only fills in reference text `asmhelp` doesn't already cover.

The full table (all mnemonics, all measured microarchitectures) is ~15MB of JSON
that gzips to ~0.6MB, hence the compressed embed.

The same generator writes SIMD destination roles to
../disasm/simd_generated.go. It uses unmasked operand access flags
from the x86 XML and skips ambiguous forms and implicit operands.
The decoder handles masking, register overlap and zeroing separately.

## Regenerating

The checked-in table is the full one. Download the sources first
(`data/download.sh`), then:

```
go generate ./internal/asmref
```

The `//go:generate` directive points the generator at `data/`, so it fails
until the download is done. Run without flags, from `internal/asmref`, the
generator reads the small fixtures under `gen/testdata` instead, which is
enough to try a change to the generator:

```
cd internal/asmref && go run ./gen -out /tmp/table.json.gz
```

The generator also prints (to stderr) any mnemonics that `golang.org/x/arch`'s
decoders know but the table is missing — a coverage hint, not an error.

## Sources

- **ARM AArch64** — the official "Exploration tools / ISA XML" release from
  developer.arm.com (the `ISA_A64_xml_*` bundle, one XML file per instruction).
  Files starting with `sysreg_` (system registers) and `AArch64-` (shared
  pseudocode) are skipped.
- **x86 / AMD64** — `instructions.xml` from https://uops.info (XED-derived,
  ~140MB). It is a benchmark dataset, not a manual: there are no description or
  syntax elements, so the `summary` attribute becomes the brief and the `string`
  attribute (e.g. `ADD (R32, M32)`) becomes a syntax form. Per-operand
  descriptions are not emitted — they restate the token already in the form.
  For every operand form and every measured microarchitecture, the first
  `<measurement>` yields uops, ports (uops.info notation, e.g. `1*p0156`),
  throughput and worst-case latency; `<IACA>` estimate nodes are skipped in
  favour of the real measurements.

`data/download.sh` fetches both dumps (URLs/version pinned to match
`golang.org/x/arch/arm64/instgen/xmlspec`). They are large and gitignored;
record the release version you used so regeneration stays reproducible.

## ARM64 instruction costs

The M1 costs in internal/cpucost/firestorm.go summarize Dougall Johnson's
[integer](https://dougallj.github.io/applecpu/firestorm-int.html) and
[SIMD and floating-point](https://dougallj.github.io/applecpu/firestorm-simd.html)
measurements for the Apple M1 Firestorm performance core. Similar forms
with the same timings share an entry. Rates are rounded reciprocal
throughput in cycles per instruction. For loads and variable-latency
operations the latency shown is a measured upper bound for the tested
inputs, not a limit on the cost of a cache miss. Missing measurements
stay blank. No execution ports are inferred.

The other ARM64 processors and additional M1 forms come from
[Hajime Suzuki's insn_bench_aarch64 reports](https://github.com/ocxtal/insn_bench_aarch64/tree/2f093eb694b1c418c92641d6968604df7ed59313/results)
(MIT, copyright 2021-2022 Hajime Suzuki). Firestorm measurements above
take precedence for matching M1 forms. When only throughput and
micro-op counts are available for a load, the same M1 form in the
reports can supply its latency. Lensm never borrows timings
from another processor.

To regenerate the table, check out revision
2f093eb694b1c418c92641d6968604df7ed59313 and run

```
cd internal/cpucost
go run ./genarm /path/to/insn_bench_aarch64/results
```

The reports give instructions per cycle. Lensm takes the reciprocal
for comparison with x86. Latencies round to whole cycles. A positive
latency below half a cycle stays unknown to avoid reporting zero.
The reports flag vector load latency as unreliable, so Lensm imports
only throughput for those loads. The table uses aligned, hot loads
and stores, full-width SIMD arrangements and ordinary arithmetic
forms. CMP and CMN use the corresponding SUBS and ADDS measurements.
The benchmarks do not give micro-op counts or execution ports.
