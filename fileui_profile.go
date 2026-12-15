package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gioui.org/layout"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

// loadProfile reads Config.ProfilePath for the open binary, or drops
// the profile when there is none. Profiles are small enough to read
// on the UI goroutine; move it to the loader if one is ever slow.
func (ui *FileUI) loadProfile() {
	ui.Profile, ui.BaseProfile, ui.ProfileFlat = nil, nil, nil
	defer ui.saveSessionState()
	if ui.Config.ProfilePath == "" || ui.File == nil {
		return
	}
	if info, err := os.Stat(ui.Config.ProfilePath); err == nil {
		ui.profileModTime = info.ModTime()
	}
	prof, flat, err := analysis.LoadProfile(ui.File.Funcs(), ui.Config.ProfilePath, ui.Config.ProfileSample)
	if err != nil {
		ui.LoadError = fmt.Errorf("profile: %w", err)
		ui.Config.ProfilePath = ""
		return
	}
	ui.Profile, ui.ProfileFlat = prof, flat
	ui.loadBaseProfile()
}

// loadBaseProfile reads Config.BaseProfilePath, a profile to compare
// the profile with, for the same value. It can come from another build,
// so only its function names are read.
func (ui *FileUI) loadBaseProfile() {
	ui.BaseProfile = nil
	if ui.Config.BaseProfilePath == "" || ui.Profile == nil {
		return
	}
	base, err := pprof.Load(ui.Config.BaseProfilePath, ui.Profile.Type, nil, nil)
	if err == nil && base.Type != ui.Profile.Type {
		err = fmt.Errorf("it has no %s", ui.Profile.Type)
	}
	if err != nil {
		ui.LoadError = fmt.Errorf("base profile: %w", err)
		ui.Config.BaseProfilePath = ""
		ui.saveSessionState()
		return
	}
	ui.BaseProfile = base
	ui.saveSessionState()
}

// profileChanged reports whether, while watching, the profile file
// changed and has been left alone for a moment, so it isn't read while
// it is still being written.
func (ui *FileUI) profileChanged() bool {
	if !ui.Config.Watch || ui.Profile == nil {
		return false
	}
	info, err := os.Stat(ui.Config.ProfilePath)
	if err != nil {
		return false
	}
	return !info.ModTime().Equal(ui.profileModTime) && time.Since(info.ModTime()) > 500*time.Millisecond
}

// layoutProfileStatus names the loaded profile in the status bar; a
// click picks which of its values to show.
func (ui *FileUI) layoutProfileStatus(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	prof := ui.Profile
	if i, ok := ui.ProfileMenu.Update(gtx); ok && i < len(prof.Types) && prof.Types[i] != prof.Type {
		ui.Config.ProfileSample = prof.Types[i]
		ui.loadProfile()
		if ui.Profile == nil {
			return layout.Dimensions{}
		}
		prof = ui.Profile
	}
	items := make([]gui.MenuItem, len(prof.Types))
	for i, t := range prof.Types {
		items[i] = gui.MenuItem{Label: t, Checked: t == prof.Type}
	}
	ui.ProfileMenu.Up = true
	return ui.ProfileMenu.Layout(gtx, th, items, func(gtx layout.Context, open bool) layout.Dimensions {
		text := fmt.Sprintf("%s · %s", filepath.Base(ui.Config.ProfilePath), prof.Type)
		if ui.BaseProfile != nil {
			text = fmt.Sprintf("%s − %s · %s", filepath.Base(ui.Config.ProfilePath), filepath.Base(ui.Config.BaseProfilePath), prof.Type)
		}
		if len(prof.Types) > 1 {
			text += " ▾"
		}
		return th.StatusText(text)(gtx)
	})
}
