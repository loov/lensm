package app

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gioui.org/layout"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/fileinfo"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
	"loov.dev/lensm/internal/sidebar"
)

type profileState struct {
	Profile, BaseProfile        *pprof.Profile
	ProfileFlat                 []int64 // in File.Funcs order
	profileInfo, baseInfo       os.FileInfo
	profileError, baseError     error
	loadingProfile, loadingBase *string // pointer identity distinguishes retries of the same path
}

func (ui *FileUI) resetProfileViews() {
	ui.Graphs.ResetProfile()
	ui.side.Loops = sidebar.Loops{}
	ui.side.Performance.ResetProfile()
	ui.side.Inspector.ResetProfile()
	for _, tab := range ui.CodeTabs {
		if tab.Code.Code != nil {
			tab.Code.Analysis().Samples(nil)
		}
	}
	if ui.Funcs != nil {
		ui.functionsStyle().SortFunctions()
	}
}

// loadProfile reads Config.ProfilePath for the open binary, or drops
// the profile when there is none.
func (ui *FileUI) loadProfile() {
	ui.setProfile(ui.Config.ProfilePath, ui.Config.ProfileSample)
}

func (ui *FileUI) setProfile(path, sample string) {
	if path == "" || ui.File == nil {
		ui.profileState = profileState{}
		ui.resetProfileViews()
		ui.saveSessionState()
		return
	}
	ui.loadingProfile = &path
	file := ui.File
	ui.runDocumentTask(func() func() {
		stamp := profileStat(path)
		prof, flat, err := analysis.LoadProfile(file.Funcs(), path, sample)
		return func() {
			if ui.loadingProfile != &path {
				return
			}
			ui.loadingProfile = nil
			ui.applyProfile(path, sample, stamp, prof, flat, err)
			ui.saveSessionState()
		}
	})
}

func (ui *FileUI) applyProfile(path, sample string, stamp os.FileInfo, prof *pprof.Profile, flat []int64, err error) {
	active := path == ui.Config.ProfilePath && sample == ui.Config.ProfileSample
	if err == nil || ui.Profile == nil || active {
		ui.Config.ProfilePath, ui.Config.ProfileSample = path, sample
		ui.profileInfo = stamp
	}
	ui.profileError = nil
	if err != nil {
		ui.profileError = fmt.Errorf("profile: %w", err)
		if ui.Profile != nil {
			ui.profileError = fmt.Errorf("showing previous profile: %w", err)
			if active && ui.loadingBase == nil {
				ui.setBaseProfile(ui.Config.BaseProfilePath)
			}
		}
		return
	}
	if ui.Profile == nil || ui.Profile.Type != prof.Type {
		ui.BaseProfile = nil
	}
	ui.Profile, ui.ProfileFlat = prof, flat
	ui.resetProfileViews()
	base := ui.Config.BaseProfilePath
	if ui.loadingBase != nil {
		base = *ui.loadingBase
	}
	ui.setBaseProfile(base)
}

// A comparison can come from another build. Only its names and sample
// type have to match.
func (ui *FileUI) setBaseProfile(path string) {
	ui.baseError = nil
	ui.loadingBase = nil
	if path == "" || ui.Profile == nil {
		ui.Config.BaseProfilePath = path
		ui.BaseProfile = nil
		ui.baseInfo = nil
		ui.Graphs.ResetProfile()
		return
	}
	ui.loadingBase = &path
	prof := ui.Profile
	ui.runDocumentTask(func() func() {
		stamp := profileStat(path)
		base, err := prof.LoadBase(path)
		return func() {
			if ui.loadingBase != &path {
				return
			}
			ui.loadingBase = nil
			ui.applyBaseProfile(path, stamp, base, err)
			ui.saveSessionState()
		}
	})
}

func (ui *FileUI) applyBaseProfile(path string, stamp os.FileInfo, base *pprof.Profile, err error) {
	if err == nil && base.Type != ui.Profile.Type {
		err = fmt.Errorf("it has no %s", ui.Profile.Type)
	}
	if err == nil || ui.BaseProfile == nil || path == ui.Config.BaseProfilePath {
		ui.Config.BaseProfilePath = path
		ui.baseInfo = stamp
	}
	if err != nil {
		ui.baseError = fmt.Errorf("base profile: %w", err)
		if ui.BaseProfile != nil {
			ui.baseError = fmt.Errorf("showing previous base profile: %w", err)
		}
		return
	}
	ui.BaseProfile = base
	ui.Graphs.ResetProfile()
}

func profileStat(path string) os.FileInfo {
	if path == "" {
		return nil
	}
	info, _ := os.Stat(path)
	return info
}

// Remember failed attempts too. Retry when the next write settles.
func (ui *FileUI) profileChanged() bool {
	if ui.loadingProfile != nil || ui.loadingBase != nil || !ui.Config.Watch || ui.File == nil || ui.Config.ProfilePath == "" {
		return false
	}
	changed := func(path string, last os.FileInfo) bool {
		now := profileStat(path)
		return !fileinfo.Same(last, now) && (now == nil || time.Since(now.ModTime()) > 500*time.Millisecond)
	}
	return changed(ui.Config.ProfilePath, ui.profileInfo) || ui.Profile != nil && changed(ui.Config.BaseProfilePath, ui.baseInfo)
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
