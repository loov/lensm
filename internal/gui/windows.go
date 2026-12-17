package gui

import (
	"fmt"
	"image"
	"log"
	"os"
	"sync"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
	"gioui.org/unit"
)

type Windows struct {
	active sync.WaitGroup
}

func (windows *Windows) Open(title string, sizeDp image.Point, run func(*app.Window) error, options ...app.Option) {
	windows.active.Go(func() {
		window := new(app.Window)
		window.Option(append([]app.Option{
			app.Title(title),
			app.Size(unit.Dp(sizeDp.X), unit.Dp(sizeDp.Y)),
		}, options...)...)
		if err := run(window); err != nil {
			log.Println(err)
		}
	})
}

func (windows *Windows) Wait() {
	windows.active.Wait()
}

// Monospace is the typeface stack for code: the user font registered by
// LoadFonts when given, then Go Mono, then whatever the system has.
const Monospace font.Typeface = "override-monospace,Go,monospace"

func LoadFonts(userfont string) ([]font.FontFace, error) {
	collection := gofont.Collection()
	if userfont == "" {
		return collection, nil
	}
	b, err := os.ReadFile(userfont)
	if err != nil {
		return nil, fmt.Errorf("read font: %w", err)
	}
	face, err := opentype.Parse(b)
	if err != nil {
		return nil, fmt.Errorf("parse font %q: %w", userfont, err)
	}
	fnt := font.Font{Typeface: "override-monospace,monospace", Weight: font.Normal}
	fface := font.FontFace{Font: fnt, Face: face}
	return append(collection, fface), nil
}
