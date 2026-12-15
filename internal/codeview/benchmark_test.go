package codeview

import (
	"image"
	"os"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/goobj"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

func BenchmarkListing(b *testing.B) {
	path := os.Getenv("LENSM_BENCH_BINARY")
	if path == "" {
		b.Skip("make bench builds the input binary")
	}
	open := func(b *testing.B) *goobj.File {
		f, err := goobj.Load(path)
		if err != nil {
			b.Fatal(err)
		}
		return f
	}
	b.Run("Open", func(b *testing.B) {
		for b.Loop() {
			if err := open(b).Close(); err != nil {
				b.Fatal(err)
			}
		}
	})
	f := open(b)
	defer f.Close()
	b.Run("Index", func(b *testing.B) {
		for b.Loop() {
			if f.Index() == nil {
				b.Fatal("index failed")
			}
		}
	})
	var code *disasm.Code
	for _, fn := range f.Funcs() {
		if fn.Name() == "runtime.schedinit" {
			var err error
			code, err = fn.Load(disasm.Options{})
			if err != nil {
				b.Fatal(err)
			}
			break
		}
	}
	if code == nil || len(code.Insts) < 100 {
		b.Fatal("need a large runtime.schedinit listing")
	}
	b.Run("Dependencies", func(b *testing.B) {
		for b.Loop() {
			analysis.Dependencies(code.Insts)
		}
	})
	b.Run("Profile", func(b *testing.B) {
		p := new(pprof.Profile)
		for i, ix := range code.Insts {
			if ix.Text != "" {
				p.Flat = append(p.Flat, pprof.Sample{ID: i, PC: ix.PC, Value: 1})
				p.Total++
			}
		}
		for b.Loop() {
			analysis.New(code).Samples(p)
		}
	})
	b.Run("Scroll", func(b *testing.B) {
		base := material.NewTheme()
		base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
		view := Style{UI: &UI{Code: code}, ShowGo: true, ShowNative: true, TextHeight: 12, Theme: gui.NewTheme(base, false)}
		gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerSp: 1, PxPerDp: 1}, Constraints: layout.Exact(image.Pt(1200, 720))}
		view.Layout(gtx)
		row := 0
		for b.Loop() {
			gtx.Ops.Reset()
			row = (row + 3) % (len(code.Insts) - 60)
			view.asm.Offset = -float32(row * 16)
			view.Layout(gtx)
		}
	})
}
