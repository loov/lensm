sample := ./testdata/testprog
LENSM ?= go run .
INPUT ?= $(sample)
BENCH ?= .
BENCHTIME ?= 500ms

arches := amd64 arm64 386 arm riscv64
boards := pico arduino esp32 esp32c3

.PHONY: help
help:
	@echo 'make run                  Open the host sample, or set INPUT to a binary or package'
	@echo 'make run/watch            Rebuild or reload INPUT on change'
	@echo 'make run/<arch>           Build and open the Linux sample ($(arches))'
	@echo 'make run/wasm             Build and open the Go WASI sample'
	@echo 'make run/profile          Record and open a host CPU profile'
	@echo 'make run/tinygo           Open the TinyGo WebAssembly sample'
	@echo 'make run/component        Open the TinyGo WASI component'
	@echo 'make run/c-wasm           Open the C WebAssembly sample'
	@echo 'make run/<board>          Open a TinyGo board sample ($(boards))'
	@echo 'make fixtures             Build all Linux and Go WASI samples without opening Lensm'
	@echo 'make profile              Record the profile without opening Lensm'
	@echo 'make audit                Rank instruction gaps and check all CPU models'
	@echo 'make coverage             Check instruction coverage on the Linux samples'
	@echo 'make validate/loops       Compare loop estimates and host benchmarks (CPU=... BENCHTIME=...)'
	@echo 'make bench                Benchmark Lensm on its own executable'
	@echo 'make test                 Run the full Go test suite'
	@echo 'Options: ARGS="-filter dot"  BENCH=BenchmarkDot  BENCHTIME=2s'

.PHONY: run run/watch test
run:
	$(LENSM) $(ARGS) "$(INPUT)"

run/watch:
	$(LENSM) -watch $(ARGS) "$(INPUT)"

test:
	go test ./... $(sample)

.PHONY: validate/loops
validate/loops:
	$(if $(strip $(BENCHTIME)),,$(error BENCHTIME must not be empty))
	LENSM_LOOP_TIME="$(BENCHTIME)" LENSM_LOOP_CPU="$(CPU)" go test -short=false -skip= -count=1 -v -run '^TestValidateLoops$$' ./internal/app

.PHONY: bench
bench: | tmp
	go build -o tmp/lensm-bench .
	LENSM_BENCH_BINARY="$(abspath tmp/lensm-bench)" go test -run '^$$' -bench 'BenchmarkListing/$(BENCH)' -benchmem -benchtime=$(BENCHTIME) ./internal/codeview

instruction_tests := ^(TestInstructionCoverage|TestDecodedHelpInBothSyntaxes|TestUnarySource|TestARMAtomics|TestLaneSemantics|TestStackDependencies|TestRegisterOverlap)$$
instruction_check := go test -count=1 -v -run '$(instruction_tests)' ./internal/goobj ./internal/asmhelp ./internal/analysis ./internal/disasm

.PHONY: audit
audit: $(addprefix build/,$(arches))
	LENSM_AUDIT=1 LENSM_COVERAGE="$(arches)" $(instruction_check)

.PHONY: coverage
coverage: $(addprefix build/,$(arches))
	LENSM_COVERAGE="$(arches)" $(instruction_check)

tmp:
	mkdir -p $@

# Only cross-compile the input. Lensm and the benchmarks run on the host.
.PHONY: fixtures $(addprefix build/,$(arches)) build/wasm
fixtures: $(addprefix build/,$(arches)) build/wasm

$(addprefix build/,$(arches)): build/%: | tmp
	GOOS=linux GOARCH=$* CGO_ENABLED=0 go build -o tmp/testprog_$*.exe $(sample)

build/wasm: | tmp
	GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -o tmp/testprog.wasm $(sample)

.PHONY: $(addprefix run/,$(arches)) run/wasm
$(addprefix run/,$(arches)): run/%: build/%
	$(LENSM) -filter '^main[.]' $(ARGS) tmp/testprog_$*.exe

run/wasm: build/wasm
	$(LENSM) -filter '^main[.]' $(ARGS) tmp/testprog.wasm

.PHONY: profile run/profile
profile: | tmp
	go test -c -o tmp/testprog_profile.exe $(sample)
	./tmp/testprog_profile.exe -test.bench='$(BENCH)' -test.benchtime='$(BENCHTIME)' -test.cpuprofile=tmp/testprog.pprof

run/profile: profile
	$(LENSM) -profile tmp/testprog.pprof -filter 'testprog[.]' $(ARGS) tmp/testprog_profile.exe

# These fixtures are checked in, so no TinyGo or LLVM installation is needed.
tinygo := run/tinygo run/component $(addprefix run/,$(boards))
.PHONY: $(tinygo) run/c-wasm
run/tinygo: testdata/tinygo/example.wasm
run/component: testdata/tinygo/component.wasm
$(addprefix run/,$(boards)): run/%: testdata/tinygo/%.elf

$(tinygo):
	$(LENSM) -filter sumInts $(ARGS) $<

run/c-wasm: testdata/c-wasm/example.wasm
	$(LENSM) $(ARGS) $<
