package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gioui.org/layout"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func TestPinExecutable(t *testing.T) {
	data, err := os.ReadFile("testdata/tinygo/esp32c3.elf")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := loadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := FileUI{Funcs: gui.NewFilterList[disasm.Func](), pickerResults: make(chan pickerResult)}
	ui.Config.Path = path
	ui.SetFile(file)
	defer ui.File.Close()
	ui.runMenuItem(layout.Context{}, menuPinBaseline)
	res := <-ui.pickerResults
	if res.err != nil || !res.ok {
		t.Fatalf("pin: %+v", res)
	}
	defer res.file.Close()
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	fn := disasm.FindFunc(res.file, "main.sumInts")
	if fn == nil {
		t.Fatal("missing main.sumInts")
	}
	if _, err := fn.Load(disasm.Options{}); err != nil {
		t.Fatal(err)
	}
	ui.pickerOpen = false
	ui.pinBaseline()
	if res := <-ui.pickerResults; res.err == nil || res.file != nil {
		t.Fatal("pinned changed file")
	}
}

func TestPinPackage(t *testing.T) {
	var closed atomic.Int32
	ui := FileUI{Document: Document{File: disasm.Share(loaderTestFile{&closed})}, Funcs: gui.NewFilterList[disasm.Func]()}
	ui.pinBaseline()
	ui.SetFile(navigationTestFile{})
	defer ui.File.Close()
	if closed.Load() != 0 {
		t.Fatal("reload released baseline")
	}
	if ui.appMenuItems()[menuStopCompare].Disabled {
		t.Fatal("cannot cancel the first pin")
	}
	ui.runMenuItem(layout.Context{}, menuStopCompare)
	if !ui.appMenuItems()[menuStopCompare].Disabled {
		t.Fatal("can still stop a canceled pin")
	}
	if closed.Load() != 1 || ui.Compare.file != nil {
		t.Fatal("stop retained baseline")
	}
}

func TestCompareStats(t *testing.T) {
	a := &disasm.Code{Insts: []disasm.Inst{{Text: "JAE", Marks: disasm.MarkBoundsCheck}, {}, {Text: "CALL", Call: "runtime.panicIndex", Marks: disasm.MarkBoundsCheck}}}
	b := &disasm.Code{Insts: []disasm.Inst{{Text: "MOV", Marks: disasm.MarkReload}}}
	summary := compareStats(sameNameFunc(16), a, sameNameFunc(32), b)
	for _, want := range []string{"Instructions 2 → 1", "Size 4 → 4 B", "Bounds checks 1 → 0", "Reloads 0 → 1"} {
		if !strings.Contains(summary, want) {
			t.Errorf("missing %q in %q", want, summary)
		}
	}
}

func TestCompareNamesakes(t *testing.T) {
	c := compareView{file: navigationTestFile{[]disasm.Func{sameNameFunc(16), sameNameFunc(32)}}}
	tab := newCodeTab(sameNameFunc(32), false)
	tab.Code.Code, _ = tab.Func.Load(disasm.Options{})
	c.update(tab, disasm.Options{})
	if got := c.other.Insts[0].PC; got != 32 {
		t.Errorf("compared with entry %d", got)
	}
}

func TestStopBeforeBaselineReady(t *testing.T) {
	var closed atomic.Int32
	ui := FileUI{Compare: compareView{pinning: true}}
	if ui.appMenuItems()[menuStopCompare].Disabled {
		t.Fatal("cannot cancel the first pin")
	}
	ui.runMenuItem(layout.Context{}, menuStopCompare)
	if !ui.appMenuItems()[menuStopCompare].Disabled {
		t.Fatal("can still stop a canceled pin")
	}
	ui.finishBaseline(pickerResult{file: loaderTestFile{&closed}, ok: true})
	if ui.Compare.file != nil || closed.Load() != 1 {
		t.Fatal("installed a canceled baseline")
	}
}
