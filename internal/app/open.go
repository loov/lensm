// Package app coordinates the Lensm window, open document and navigation.
package app

import (
	"image"
	"strconv"

	"gioui.org/app"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/gui"
)

func Open(config FileUIConfig, font, filter string, textSize int, explicitTextSize bool) (*gui.Windows, error) {
	fonts, err := gui.LoadFonts(font)
	if err != nil {
		return nil, err
	}
	windows := &gui.Windows{}

	theme := material.NewTheme()
	theme.Shaper = text.NewShaper(text.WithCollection(fonts))
	theme.TextSize = unit.Sp(textSize)

	ui := NewFileUI(windows, theme)
	if explicitTextSize {
		ui.SettingsDialog.TextSize.SetText(strconv.Itoa(textSize))
	} else {
		theme.TextSize = unit.Sp(ui.Settings.TextSize)
	}
	if config.Path == "" {
		config.Path = ui.Settings.LastPath
	}
	ui.Config = config
	ui.Funcs.SetFilter(filter)

	// With its own title bar the window is not decorated, which on
	// macOS puts the content under a transparent title bar.
	windows.Open("lensm", image.Pt(1400, 900), ui.Run, app.Decorated(!customTitleBar))

	return windows, nil
}
