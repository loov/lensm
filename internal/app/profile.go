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

type profileState struct {
	Profile, BaseProfile        *pprof.Profile
	ProfileFlat                 []int64 // in File.Funcs order
	profileModTime, baseModTime time.Time
	profileError, baseError     error
}

// loadProfile reads Config.ProfilePath for the open binary, or drops
// the profile when there is none. Profiles are small enough to read
// on the UI goroutine; move it to the loader if one is ever slow.
func (ui *FileUI) loadProfile() {
	ui.setProfile(ui.Config.ProfilePath, ui.Config.ProfileSample)
}

func (ui *FileUI) setProfile(path, sample string) {
	defer ui.saveSessionState()
	if path == "" || ui.File == nil {
		ui.profileState = profileState{}
		return
	}
	stamp := profileTime(path)
	prof, flat, err := analysis.LoadProfile(ui.File.Funcs(), path, sample)
	active := path == ui.Config.ProfilePath && sample == ui.Config.ProfileSample
	if err == nil || ui.Profile == nil || active {
		ui.Config.ProfilePath, ui.Config.ProfileSample = path, sample
		ui.profileModTime = stamp
	}
	ui.profileError = nil
	if err != nil {
		ui.profileError = fmt.Errorf("profile: %w", err)
		if ui.Profile != nil {
			ui.profileError = fmt.Errorf("showing previous profile: %w", err)
			if active {
				ui.setBaseProfile(ui.Config.BaseProfilePath)
			}
		}
		return
	}
	if ui.Profile == nil || ui.Profile.Type != prof.Type {
		ui.BaseProfile = nil
	}
	ui.Profile, ui.ProfileFlat = prof, flat
	ui.setBaseProfile(ui.Config.BaseProfilePath)
}

// A comparison can come from another build. Only its names and sample
// type have to match.
func (ui *FileUI) setBaseProfile(path string) {
	ui.baseError = nil
	if path == "" || ui.Profile == nil {
		ui.Config.BaseProfilePath = path
		ui.BaseProfile = nil
		ui.baseModTime = time.Time{}
		return
	}
	stamp := profileTime(path)
	// Reloading the same file without the binary loses resolved names
	// for frames with only a PC, creating a difference against itself.
	if path == ui.Config.ProfilePath && ui.profileError == nil && !stamp.IsZero() && stamp.Equal(ui.profileModTime) {
		ui.Config.BaseProfilePath = path
		ui.baseModTime = stamp
		ui.BaseProfile = ui.Profile
		return
	}
	base, err := pprof.Load(path, ui.Profile.Type, nil, nil)
	if err == nil && base.Type != ui.Profile.Type {
		err = fmt.Errorf("it has no %s", ui.Profile.Type)
	}
	if err == nil || ui.BaseProfile == nil || path == ui.Config.BaseProfilePath {
		ui.Config.BaseProfilePath = path
		ui.baseModTime = stamp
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
	return changed(ui.Config.ProfilePath, ui.profileModTime) || ui.Profile != nil && changed(ui.Config.BaseProfilePath, ui.baseModTime)
}

// layoutProfileStatus names the loaded profile in the status bar; a
// click picks which of its values to show.
func (ui *FileUI) layoutProfileStatus(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	prof := ui.Profile
	if i, ok := ui.ProfileMenu.Update(gtx); ok && i < len(prof.Types) && prof.Types[i] != prof.Type {
		ui.setProfile(ui.Config.ProfilePath, prof.Types[i])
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
