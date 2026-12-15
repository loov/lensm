package app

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
	defer ui.saveSessionState()
	ui.profileError = nil
	if ui.Config.ProfilePath == "" || ui.File == nil {
		ui.Profile, ui.BaseProfile, ui.ProfileFlat = nil, nil, nil
		ui.baseError = nil
		ui.profileModTime, ui.baseModTime = time.Time{}, time.Time{}
		return
	}
	ui.profileModTime = profileTime(ui.Config.ProfilePath)
	prof, flat, err := analysis.LoadProfile(ui.File.Funcs(), ui.Config.ProfilePath, ui.Config.ProfileSample)
	if err != nil {
		ui.profileError = fmt.Errorf("profile: %w", err)
		if ui.Profile != nil {
			ui.profileError = fmt.Errorf("showing previous profile: %w", err)
		}
		return
	}
	if ui.Profile == nil || ui.Profile.Type != prof.Type {
		ui.BaseProfile = nil
	}
	ui.Profile, ui.ProfileFlat = prof, flat
	ui.loadBaseProfile()
}

// A comparison can come from another build. Only its names and sample
// type have to match.
func (ui *FileUI) loadBaseProfile() {
	defer ui.saveSessionState()
	ui.baseError = nil
	if ui.Config.BaseProfilePath == "" || ui.Profile == nil {
		ui.BaseProfile = nil
		ui.baseModTime = time.Time{}
		return
	}
	ui.baseModTime = profileTime(ui.Config.BaseProfilePath)
	base, err := pprof.Load(ui.Config.BaseProfilePath, ui.Profile.Type, nil, nil)
	if err == nil && base.Type != ui.Profile.Type {
		err = fmt.Errorf("it has no %s", ui.Profile.Type)
	}
	if err != nil {
		ui.baseError = fmt.Errorf("base profile: %w", err)
		if ui.BaseProfile != nil {
			ui.baseError = fmt.Errorf("showing previous base profile: %w", err)
		}
		return
	}
	ui.BaseProfile = base
}

func profileTime(path string) time.Time {
	if path != "" {
		if info, err := os.Stat(path); err == nil {
			return info.ModTime()
		}
	}
	return time.Time{}
}

// Remember failed attempts too. Retry when the next write settles.
func (ui *FileUI) profileChanged() bool {
	if !ui.Config.Watch || ui.File == nil || ui.Config.ProfilePath == "" {
		return false
	}
	changed := func(path string, last time.Time) bool {
		now := profileTime(path)
		return !now.Equal(last) && time.Since(now) > 500*time.Millisecond
	}
	return changed(ui.Config.ProfilePath, ui.profileModTime) || ui.profileError == nil && ui.Profile != nil && changed(ui.Config.BaseProfilePath, ui.baseModTime)
}

// layoutProfileStatus names the loaded profile in the status bar; a
// click picks which of its values to show.
func (ui *FileUI) layoutProfileStatus(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	prof := ui.Profile
	if i, ok := ui.ProfileMenu.Update(gtx); ok && i < len(prof.Types) && prof.Types[i] != prof.Type {
		old := ui.Config.ProfileSample
		ui.Config.ProfileSample = prof.Types[i]
		ui.loadProfile()
		if ui.profileError != nil {
			ui.Config.ProfileSample = old
			ui.saveSessionState()
		}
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
