package app

import (
	"gioui.org/layout"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/graphs"
)

func (ui *FileUI) graphStyle() graphs.Style {
	var focus string
	profile := ui.Profile
	if ui.BaseProfile != nil {
		profile = nil // comparisons match by name across builds
	}
	if tab := ui.activeTab(); tab != nil {
		focus = tab.Name
		if profile != nil {
			focus = profile.LabelFor(disasm.Ref(tab.Func))
		}
	}
	return graphs.Style{
		View: &ui.Graphs, Theme: ui.Theme,
		Profile: ui.Profile, BaseProfile: ui.BaseProfile, Focus: focus,
		Below: ui.graphBelow(), FlameUp: ui.Settings.FlameUp,
		Open: func(name string) {
			if profile == nil {
				ui.openTab(ui.findFunc(name), true)
				return
			}
			ui.openTab(disasm.Resolve(ui.File, profile.Body(name)), true)
		},
	}
}

func (ui *FileUI) layoutProfileGraph(gtx layout.Context) layout.Dimensions {
	return ui.graphStyle().Layout(gtx)
}
