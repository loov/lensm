package codeview

import (
	"image"
	"os"
	"testing"

	"gioui.org/font/gofont"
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
			if _, err := f.Index(b.Context()); err != nil {
				b.Fatal(err)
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
	b.Run("LoadProfile", func(b *testing.B) {
		profile := os.Getenv("LENSM_BENCH_PROFILE")
		if profile == "" {
			b.Skip("set LENSM_BENCH_PROFILE to a CPU profile of LENSM_BENCH_BINARY")
		}
		for b.Loop() {
			if _, _, err := analysis.LoadProfile(f.Funcs(), profile, ""); err != nil {
				b.Fatal(err)
			}
		}
	})
	p := new(pprof.Profile)
	for i, ix := range code.Insts {
		if ix.Text != "" {
			p.Flat = append(p.Flat, pprof.Sample{ID: i, PC: ix.PC, Value: 1})
			p.Total++
		}
	}
	b.Run("Profile", func(b *testing.B) {
		for b.Loop() {
			analysis.New(code).Samples(p)
		}
	})
	b.Run("Scroll", func(b *testing.B) {
		base := material.NewTheme()
		base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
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

	// Measure the listing and Inspect together with a moving pointer.
	for _, action := range []string{"ScrollAnalysis", "Hover", "Switch"} {
		b.Run(action, func(b *testing.B) {
			base := material.NewTheme()
			base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
			view := Style{
				UI: &UI{Code: code}, Inspector: new(Inspector), Theme: gui.NewTheme(base, false), TextHeight: 12,
				ShowGo: true, ShowNative: true, ShowSource: true, ShowHelp: true, ShowDependencies: true,
				CPU: "ADL-P", Cost: "latency", Marks: ^disasm.Mark(0), Profile: p,
			}
			gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerSp: 1, PxPerDp: 1}, Constraints: layout.Exact(image.Pt(1200, 720))}
			panel := gtx
			panel.Constraints = layout.Exact(image.Pt(320, 720))
			draw := func() {
				gtx.Ops.Reset()
				view.Inspector.Layout(panel, view)
				view.Layout(gtx)
			}
			draw()
			c := view.columns(gtx)
			view.mousePosition.X = c.asm.Min + 5
			view.mousePosition.Y = float32(c.lineHeight * 8)
			draw()
			if view.Inspector.hoverCode != code {
				b.Fatal("pointer missed the listing")
			}
			var funcs []disasm.Func
			if action == "Switch" {
				for _, name := range []string{"runtime.mallocgc", "runtime.schedinit"} {
					fn := disasm.FindFunc(f, name)
					if fn == nil {
						b.Fatalf("missing %s", name)
					}
					if _, err := fn.Load(disasm.Options{}); err != nil {
						b.Fatal(err)
					}
					funcs = append(funcs, fn)
				}
			}
			row := 0
			for b.Loop() {
				switch action {
				case "ScrollAnalysis":
					row = (row + 3) % (len(code.Insts) - 60)
					view.asm.Offset = -float32(row * c.lineHeight)
				case "Hover":
					row = (row + 1) % 32
					view.mousePosition.Y = float32(row*c.lineHeight + c.lineHeight/2)
				case "Switch":
					next, err := funcs[row].Load(disasm.Options{})
					if err != nil {
						b.Fatal(err)
					}
					view.UI = &UI{Code: next, mousePosition: view.mousePosition}
					row = 1 - row
				}
				draw()
			}
		})
	}
}
