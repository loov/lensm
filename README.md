# lensm

A tool for viewing assembly and source side by side.

![Screenshot](./screenshot.webp)

I wrote a [blog post](https://www.storj.io/blog/lensm) on why and how the
core of it works.

## Install

```
go install loov.dev/lensm@main
```

On Linux you may need some [additional
dependencies](https://gioui.org/doc/install/linux). Add `-tags nowayland`
or `-tags nox11` to skip building the Wayland or X11 backend.

To build this checkout:

```
go build -o lensm .
```

GitHub Actions builds macOS disk images for Apple Silicon and Intel.
Download the DMG artifact from a CI run, open it and drag `Lensm.app` to
Applications. The builds have an ad-hoc signature, so the first launch
may need Control-click, Open. To build the DMG yourself:

```
./scripts/build-macos-dmg.sh 0.0.0 1 "$(go env GOARCH)"
```

## Usage

Pass the binary on the command line, or start lensm without arguments
and open one from the toolbar.

```
lensm -watch lensm
```

The binary has to be built on your machine, otherwise lensm can't find
the source files.

| Flag | Meaning |
|------|---------|
| `-watch` | reload the binary when it changes |
| `-filter regexp` | start with the function list filtered |
| `-context n` | source lines shown around each referenced line (default 3) |
| `-comments path` | comments file, instead of `<executable>.lensm-comments.json` |
| `-text-size n` | text size for this run; Settings saves one for later runs |
| `-font path` | font file to use instead of the bundled ones |
| `-profile path` | show a pprof profile of the binary next to the code |
| `-cpuprofile path` | write a CPU profile of lensm itself |

## Trying the app from a checkout

Run `make help` in the repository root to list the targets. Each
`run` target launches the current checkout on your machine.

```sh
make run/amd64
make run/arm64
make run/profile
make run/wasm
make run/watch
make run INPUT=./my-binary ARGS="-filter dot"
```

The architecture targets cross-compile `testdata/testprog` for Linux.
Try `make run/386`, `make run/arm` or `make run/riscv64` for other
CPUs. `make run/wasm` builds the same program for WASI. The TinyGo
and C targets, such as `make run/pico` and `make run/c-wasm`, open
checked-in binaries.

`make run` opens the sample package for the host architecture.
`make run/watch` rebuilds it on edits. Both accept `INPUT` for a
different Go main package directory or binary. Use `ARGS` to pass
Lensm flags to any run target.

`make run/profile` records a fresh CPU profile of the host benchmarks
and opens the matching test binary. Try
`make run/profile BENCH=BenchmarkDot BENCHTIME=2s` for a single loop.
To prepare the inputs in `tmp/` without opening a window, run
`make fixtures` and `make profile`.

Run `make coverage` to check instruction help, dependency links, CPU
measurements and navigation on five Linux targets. CI checks the rates
per 100 instructions against minimums in `internal/goobj/coverage_test.go`
and verifies sample totals on amd64. Both coverage and audit also check
specific instruction effects in both syntaxes, register overlap, lane
widths and stack dependencies.

Run `make audit` for the five most frequent gaps per category and
measurements for every selectable processor. The read/write count
isolates non-branch instructions with complete effects that both read
and write registers or flags. The audit also checks register inputs
against a backwards search for the last writer of each byte in the
block. The counts describe these fixtures, not the entire ISA.

`make bench` builds Lensm and measures opening and indexing the binary,
then exercises dependency tracking, sample attribution and scrolling in
`runtime.schedinit`. Use `make bench BENCH=Scroll BENCHTIME=2s` to
measure just the layout work for scrolling without a GPU or window.

### Where to change the code

The root command parses flags and starts the desktop app or MCP server.
The packages below live under `internal/`.

| Change | Start here |
| --- | --- |
| Open a binary or decode an instruction | `goobj` reads binaries. `disasm` defines the shared listing and decoded effects. |
| Explain an instruction or estimate its cost | `asmref` supplies reference data. `asmhelp` explains instructions and `cpucost` matches operand forms to CPU measurements. |
| Compute dependencies, idioms, loops, selection stats or profile weights | `analysis.Function` derives these from one listing without Gio. |
| Draw code, jump arrows, tooltips or the inspector | `codeview` owns the viewport, selection and inspector. |
| Change a panel or graph | `sidebar`, `graphs` and `comparison` own their controls. `gui` holds reusable widgets. |
| Add a command or change navigation | `app/menu.go` defines command keys and actions. `app/actions.go` handles keyboard input. `app/navigation.go` owns tabs and history. |

A tab can share its `disasm.Code` with other readers. Treat the listing
as immutable. Use the tab's `codeview.UI.Analysis()` for derived data.
Changing the CPU replaces measurements and changing the profile replaces
sample weights. Jump layout depends on the viewport and stays in `codeview`.

For reloads, start in `app/document.go`. The current document stays
visible until the requested load succeeds. Background readers acquire
their own file references. `app/session.go` saves positions and profile
choices per binary.

Run `go test ./...` for the full suite. To check a layout without
opening a window, render a sample with the flags in `render_test.go`.

```sh
make build/amd64
go test -run TestRender . -render tmp/inspector.png \
    -render.path tmp/testprog_amd64.exe -render.func main.dot \
    -render.panel inspector -render.row 3 -render.through 7
```

## Assembly examples

Choose **Assembly Examples** in Help on macOS, in the lensm menu on
other platforms, or on the empty screen. Pick a lesson and switch
between amd64 and arm64 to see how the same Go source compiles.
Hover over instructions for explanations or right-click a source line
to step through the matching instructions. Escape returns to your file.

Compare **One accumulator**, **Two accumulators** and **Four accumulators**.
They sum the same input with one, two or four independent running totals.
Each register shows the partial sums for the integers 1 through 8.
Hover over a sum to follow it into the next iteration. These are worked
examples for that input. The CPU estimate models a steady stream of
integers and excludes setup, leftovers and the final additions.
Open `main.sumInts`, `main.sumPairs` and `main.sumQuads` with
`make run/amd64` or `make run/arm64`. Compare the first loop in each.
Divide cycles per iteration by the number of elements processed per pass.
Run `make run/profile BENCH=BenchmarkAccumulators` to measure the same
1,024 integers on the host.

In an accumulator lesson, select your host architecture and click
**Run benchmarks** to compile and run the bundled sums on your machine.
Alternatively, use `make validate/loops` on amd64 or arm64 to compare predicted
cycles per element with the median time per element over three runs.
Set `CPU` to a Lensm model and `BENCHTIME` to a Go benchmark duration.
Lensm analyzes the benchmark executable itself. Speedups compare each
column with its one-accumulator result. The host can differ from the
model, and the measurements include the entire function call.

The first visit to each architecture uses the local Go toolchain on
PATH to build the bundled example program for Linux. Lensm reads
the code without running it, then deletes the temporary files.

## Sidebar and navigation

The left sidebar groups six panels by task.

- **Functions** and **Comments** help you find code. In Functions, filter
  by name or package and sort the matches by size, cost mark count or
  profile share. Choose Name to restore the usual order.
- **Instruction inspector**, **Loops** and **Performance** explain the
  open function, from individual instructions to whole loops.
- **Calls** lists direct callers. With a profile, select Graph in the
  panel header to see callers and callees around the open function.

Use the chevron beside Back and Forward to open the history menu. It
lists the newest visit first and marks the current one.

## Keys

`Cmd` is `Ctrl` outside macOS. Hold the modifier to see the panel
numbers and the Sort by shortcut. Press `?` to see all shortcuts.

| Key | Action |
|-----|--------|
| `Cmd+P` | go to a function by name, or by an address such as `0x4a2f10` |
| `Cmd+F` | in the code, find in the open function; elsewhere, filter the function list |
| `Down`, `Enter` | from the filter, move into the function list; `Enter` there keeps the previewed function open |
| `Enter`, `Cmd+G` | next match, with `Shift` the previous |
| `Cmd+O` | open a binary |
| `Cmd+,` | settings |
| `Cmd+B` | show or hide the sidebar |
| `Cmd+1`, `Cmd+2` | show Functions or Comments |
| `Cmd+3`, `Cmd+4`, `Cmd+5` | show Instruction inspector, Loops or Performance |
| `Cmd+6` | show Calls |
| `Cmd+S` | open Sort by in Functions, then press a number or use `Up` and `Down` followed by `Enter`. `Escape` cancels |
| `Ctrl+Tab`, `Ctrl+Shift+Tab` | next and previous tab |
| `Cmd+W` | close the tab |
| `Alt+Left`, `Alt+Right` | back and forward between functions, also `Cmd+[` and `Cmd+]` |
| `Up`, `Down`, `Page Up`, `Page Down`, `Home`, `End` | move between instructions or source lines, with `Shift` to select |
| `Tab` | move to the matching line in the other column |
| `Right`, `Left` | follow a jump or call, and come back |
| `Cmd+C` | copy the selection |
| `Enter` | comment on the selected line |
| `Escape` | close the find bar, clear the selection or leave a comment |

Double-click a line to comment on it. With the inspector open, a
double-click on an instruction pins it. Press Enter to edit the comment
on the selected instruction.

Right-click an instruction to bring its source line beside it, or a
source line to bring its instructions. When a line compiled into
several runs, each right-click steps to the next.

## Instruction costs

Choose **x86 CPU** or **ARM64 CPU** from the app menu (**View** on
macOS) or Settings. Lensm remembers the choices separately. Changing
the reference CPU updates the listing, inspector and analysis without
changing the binary or its profile.

- x86 defaults to Intel Alder Lake P-core (ADL-P) and uses
  [uops.info measurements](https://uops.info/table.html).
- ARM64 defaults to [Apple M1 Firestorm](https://dougallj.github.io/applecpu/firestorm.html).
  The [ARM64 benchmarks](https://github.com/ocxtal/insn_bench_aarch64#results)
  also cover AWS Graviton2 and Graviton3, GCP Ampere Altra, NXP LX2160A,
  Raspberry Pi 3 and Snapdragon 8cx Gen 3. Only M1 has micro-op counts
  among these ARM64 choices. Memory timings assume hot data.

Choose **Instruction Cost** from the app menu (the **View** menu on
macOS) or from Settings → Code view. The column works with or without
a profile. Choose latency in cycles, reciprocal throughput in cycles
per instruction, micro-ops, encoded size in bytes or memory access
(read, write or both). Bars scale to the largest value in the function.
Missing data stays blank. A zero is a measured value and ≤ marks an
upper bound. Lensm uses the longest applicable input latency, including
the address registers on a load. An instruction like `XORL AX, AX` can
have a separate measurement for identical operands.

Profile samples keep their own column.
Select **Profile only** to hide the extra column.

## Instruction inspector

Open the **Instruction inspector** with the circled i in the sidebar.
Hover over an instruction in Go or native syntax, or step with Up and
Down. Double-click an instruction to pin it while you explore other rows
or functions. Double-click another instruction to move the pin, or clear
**Pin** to follow the pointer again. Opening or rebuilding a binary
clears the pin.

Drag across two or more assembly rows to see their size and measured
micro-ops at the top of Inspect. On x86 and ARM64, the panel also
shows the critical path and any available port estimates. Pinning
holds the instruction details while the stats follow your selection.
With Inspect closed, the stats appear below the assembly. The dependency
timeline appears beside the assembly with Inspect open or closed.

For copies and SIMD operations, follow the arrows from the inputs
above to the results below. Matching labels identify the same value.
Diagrams marked **example** show illustrative values in bold below
the labels. They use the same value wherever an input lane repeats.
Expressions such as `A0+B0` show which lanes combine. For byte lookups
with runtime indices, one cell represents the table. Lanes run from
low to high, left to right. The caption identifies any subset shown.

Run `make run/arm64`, open `main.splitRGB` and hover over `VLD3`.
Each output register takes every third byte. Move to `VST1` to see
the registers stored in consecutive eight-byte blocks. For vector
arithmetic, open `internal/chacha8rand.block` and hover over `VADD`.

Decoded operands use the decoder's order and register names. Reads
and writes include implicit registers and address inputs, with aliases
grouped by the containing register. Register widths describe storage,
even for instructions that use just one lane. Examples use illustrative
values. Each register has a row showing the bytes read and written,
with the low bits on the right. A write includes any upper bits the
instruction clears.
X86 vector registers use the full ZMM width to show the parts a
narrower instruction leaves untouched.

The selected CPU supplies reference measurements where
available.

### Compiler idioms

Hover over an instruction in Go asm or Native to see what the compiler
is doing. For example, hovering over either `TEST RAX, RAX` or the
following `JE` shows that the pair branches when RAX is zero. Timings
refer to the instruction under the pointer. The inspector shows the
full explanation.

Lensm recognizes a subset of x86 and ARM64 patterns, including register
clearing, scaled arithmetic on x86, zero tests and Go runtime helpers.
The interpretation uses decoder register names in both views. The
inspector lists flag changes separately.

## Loops

On x86 and ARM64, open the Loops panel and click a row to select the
assembly from the backward branch's target through its last nested
loop or the branch itself, whichever comes later. Try
`lensm ./testdata/testprog` and open `main.dot`. The sidebar counts
instructions, bytes, decoded memory accesses, branches and cost marks.
For a single path around the loop, each row shows the writer of a
register or fixed stack slot and the first read on the next pass. A
`+N` counts additional reads. Hover over the row to trace all of them
in pink. A small return arrow marks a register read and written by
the same operand. With **Dependencies** on, hovering over a register
in the listing also shows links across the branch.

The labels suggest what each value does. In `main.dot` the loaded
value feeds the next multiply, while the accumulator feeds the next
addition. A cycle count appears when the value feeds back into its
own writer in one pass and latency data is available. Amber marks
every such chain tied for the estimated limit. Calls, internal
branches and missing effects prevent this analysis.

The throughput estimate combines register and stack dependencies across
iterations, measured port pressure and the busiest instruction form. These
limits overlap, so the largest sets the estimated cycles per iteration.
A partial estimate omits missing costs. The ≈ sign on the chain line
indicates an upper bound or instruction-wide latency. This model assumes
steady execution and ignores cache misses, branch misses, memory aliases
and front-end limits. Compare it with a benchmark before changing code.

Hover over a loop's backward jump line beside the assembly to see its
stats without changing the selection. Amber bars mark the instructions
behind the estimated throughput limit. Select the loop to keep the bars
visible. The **Limit** line identifies the repeating dependency chain,
execution port group or instruction form. If limits tie, Lensm shows one,
preferring the chain, then the port group. With a profile, the line shows
the loop's share of flat samples vertically when there is room. For
long jumps, hover over either end of the split arrow.

These are approximate ranges. A backward branch must lie on a cycle,
but its span can include cold instructions or nested loops. With a
profile, ranges sort by flat samples in the current function. Their
percentages use the whole profile and can overlap.

## Profiles

Open a pprof profile with Open Profile in the menu or `-profile`, and
each instruction and source line shows its share of the samples. The
buttons on the right edge show the whole profile as a call graph or a
flame graph. Compare Profile With loads a second profile and shows the
change, red where time grew and green where it shrank. When comparing
profiles, flame graph widths count samples from both profiles so that
calls that disappeared still show up.

A sample anywhere inside an instruction counts toward that instruction.
A recursive stack contributes only once to each source line it visits.
With Watch enabled, a failed profile update leaves the last valid
samples for the current build visible with a warning. Lensm retries
when the file changes. Closing the profile also closes its comparison.

In the graphs, drag or scroll to pan and hold `Cmd` and scroll to zoom.
In the flame graph, click a frame to zoom to it, double-click or
`Cmd`-click to open its function, and press `Escape` to zoom out.

To try a CPU profile, build and run the sample benchmarks from the
repository root. Open the same binary in Lensm so the instruction
addresses match the profile.

```sh
go test -c -o testprog_profile.exe ./testdata/testprog
./testprog_profile.exe -test.bench=. -test.cpuprofile=testprog.pprof
lensm -profile testprog.pprof -filter dot testprog_profile.exe
```

Use `-test.bench=BenchmarkDot` to sample just the dot product, or add
`-test.benchtime=5s` for more samples per benchmark.

### Performance

Select an observation and choose **Inspect instruction** to pin its
assembly, worked example and available CPU measurements in Inspect.
Clear **Pin** to resume following the pointer.

Click the light bulb in the sidebar for the open function's spills,
bounds checks, allocations, indirect calls and other candidates. The
panel flags instructions with a reference latency of at least eight
cycles. Use this threshold to find instructions worth measuring.

Performance and Inspect also flag self-copies, matching stack stores
and reloads, multiply-add opportunities and loop dependency chains.
Check the source before acting on a hint. A move can serve as padding,
and fusing a multiply and add can change floating-point rounding.

Open Filters to see counts and choose which cost marks and compiler
notes appear in the code. Marked instructions only narrows the list to
the enabled cost marks.

With a profile, the panel includes sampled instructions and ranks rows
by their largest share of the selected profile value, either at the
instruction or in callees below it. A sample alone doesn't identify
the cause. Click a row to jump to the instruction and see what to check.

## Comparing builds

Choose Pin as Baseline in the File menu before editing. For example, run
`lensm -watch ./testdata/testprog`, open `main.dot`, pin the build and
edit the function. Each successful rebuild updates the right side. The
left side keeps the pinned build for every function. The header compares
instruction counts, symbol sizes where known and cost marks. Pin again
to replace the baseline or choose Stop Comparing to release it.

If several baseline functions share the name and none matches the
current entry address, choose an entry in the comparison header to
see the diff. You can also switch entries there to check the match.

To include measured timings, save `go test -bench=. -count=5` output from
each build under the same conditions. Open the two files with Before
and After in the comparison. Next cycles through matching package and
benchmark names, including subtests and CPU count. The operating system,
architecture and CPU model must match when present. Times are medians,
reported for the whole benchmark across the imported runs. Import new
results after each rebuild.

Compare With in the menu loads another build of the program and shows
the open function from both side by side. The instructions are aligned
and the removed and added ones marked. Addresses and branch distances
don't count as changes, since they shift whenever code moves.

## Instruction dependencies

Turn on **Dependencies** in the app menu (**View** on macOS). Hover
over an instruction or move with the arrow keys. Purple arrows point
to earlier instructions that supply inputs. Teal arrows point to later
instructions that use the result. For flags and implicit registers,
the arrow points to the instruction name.

Hover over a register in either assembly column to follow its chain
through the visible instructions. The darker links touch the hovered
row. Lighter links continue through intermediate results, including
moves to other registers. Hover over the mnemonic for direct links only.
These are instruction dependencies. An instruction with several outputs
may not use every input for every output.

The trace normally stays within one basic block on amd64, 386 and arm64.
For a selected loop, the arrows follow the same path as the timeline.
A read can have several sources. For example, writing AL replaces
only the low byte of RAX. A later read of AH still uses the earlier
writer, while a read of AX can use both. The trace also tracks
overlapping XMM, YMM and ZMM registers, including the individual lanes
selected by PINSR and PEXTR, and indexed arm64 vector lanes.

It follows address registers and stops at calls, jumps, branch targets
and unrecognized instructions. It links a store and load at the same fixed stack
offset and width. A stack pointer change, overlapping write or store
through an unknown address breaks the link. Inspect explains partial effects, such as a
variable shift count or an AVX-512 mask. For masked writes the arrows
include possible inputs from lanes that might be preserved.

## Critical path experiment

Select two or more instructions to see the estimate. Blank lines at
either end of the selection are ignored. Instruction, byte and micro-op
counts cover the whole selection.

The timeline, critical path and port demand normally stop at the first
basic block boundary. If the selection starts inside a loop with a
single path back to the top, Lensm assumes the loop continues. It follows
that path through the selected instructions up to the backward branch,
skipping exits. The timeline shows at most one iteration.

Turn on **Dependencies** to highlight a longest chain of register and
flag dependencies in blue. If an instruction on the path has
missing or partial effects, Inspect identifies it and omits the path
estimate.
When every row has a measured latency, Lensm weights the chain by
the input that supplied each dependency on the selected CPU. The
estimate includes the slowest input available at entry. Inspect labels
upper bounds and fallback estimates that use the whole instruction
when an individual input lacks a measurement. Otherwise each
instruction has equal weight and Lensm reports a length without cycles.

The **Dependency Timeline** column lines up each bar with its instruction
and scrolls with the assembly. Drag its left edge to resize it. The column
hides when space is tight. Toggle it in the **View** menu on macOS or
the lensm menu elsewhere.

Blue bars trace one longest chain. Green bars show work that can overlap
it. Dots show time waiting for an input. A short tick marks zero latency.
If timing is incomplete the whole chart uses dependency steps. The bars
model data dependencies, so actual scheduling and resource contention
can differ.

Hover over a bar to highlight its instruction and see its inputs. Rows
are numbered from the top of the selection. For example, `Needs X0 from
row 1` means row 1 supplies X0 and determines when this bar starts.
`Uses` lists other inputs from the selection.

Try `make run/amd64` and select the three rows from
MULSD through INCQ in `main.dot`. ADDSD needs the product in X0 while
the counter increment can run independently. Extend the selection
through CMPQ and JLE to see how the comparison uses the incremented
counter and the branch uses the resulting flags.

For a longer example, run `make run/amd64 ARGS="-filter OnesCount64"`
and select the first instruction through the last ANDL before RET in
`math/bits.OnesCount64`.

Port demand estimates the busiest measured Intel port group. For each
observed group it counts micro-ops restricted to those ports, divided
by the number of ports. Coverage excludes unsupported expressions.
These static estimates omit other memory aliases, cache misses, branch
prediction, dependencies between iterations and front-end limits.

## MCP

Run lensm as an MCP server over stdio:

```
lensm mcp [-comments ./lensm.lensm-comments.json] ./lensm
```

Flags go before the path.

The server has tools to list functions, read a function's source with
its Go and native assembly, and read and write comments. `get_function`
returns 500 instructions at a time, and `views`, `offset` and `limit`
pick what comes back. When several functions share a name, pass the
corresponding address from the `entries` array in `list_functions` as
`entry` to `get_function`. An empty address means the binary provides
no entry. Omitting `entry` selects the first match for `get_function`.
For a source comment, pass the same `entry` to `set_comment` or let
Lensm find a body containing the requested file and line.

`asm_total` and `asm_offset` count instructions. To continue a truncated
page, add the number of returned instructions to `asm_offset`. The
`index`, `ref_offset` and `related` fields refer to display rows, which
include spacers before jump targets.

The app can serve MCP over HTTP too. Settings starts a server at
`http://127.0.0.1:7077/mcp`, or another port if that one is taken, for
the binary that is open. It listens only on loopback and refuses
requests from web pages, but it has no authentication: any program on
the machine can read the code and write comments while it runs.

Comments are saved next to the binary in
`<executable>.lensm-comments.json`, keyed by function name. When the app
and `lensm mcp` save the same file, each keeps the other's changes, and
only two edits of the same comment go to the last writer. Both use a
.lock file beside the comments file to take turns merging and saving.
Share one comments file only between builds of the same program.

## Other compilers

Functions come from the symbol table and source from DWARF, so a C, C++
or Rust program built with `-g` shows its source too. On macOS lensm
reads the debug info from the `.dSYM` bundle next to the binary. C++ and
Rust names are demangled, and C++ keeps the signature so overloads stay
apart. A function is listed under the file it was written in, which for
inlined code isn't always the file of its first instruction.

### WebAssembly

Modules from `GOOS=wasip1 GOARCH=wasm`, TinyGo or anything else are shown
as WAT, with calls resolved to function names and branches drawn as
jumps. The Statements column spells the same code as expressions, such
as `l2 = i32[p0 + l1] + l2`, each on the row of the instruction that
completes it.

- Go records a source position per resume point, not per instruction, so
  the instructions between two resume points share one line.
- TinyGo and clang write DWARF, which is per statement. All of TinyGo's
  wasm targets work.
- A `wasip2` build is a component; its functions are listed under the
  core module they belong to, as in `main/main.sumInts`.

### Microcontrollers

- TinyGo's Cortex-M targets (`pico`, `pico2`, `feather-m4`, `teensy40`,
  ...) are Thumb code. The decoder is generated from ARM's architecture
  reference and covers Thumb-1, Thumb-2, IT blocks and floating point.
  Literal pools show as `.word` data.
- 32-bit RISC-V targets, such as the ESP32-C3, use the RISC-V decoder.
- AVR (`arduino`, `attiny`, ...) and Xtensa (`esp32-*`, `nodemcu`,
  `d1mini`) have decoders of their own, in GNU objdump's syntax.
