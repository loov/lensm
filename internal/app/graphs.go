package app

import (
	"gioui.org/layout"

	"loov.dev/lensm/internal/graphs"
)

func (ui *FileUI) graphStyle() graphs.Style {
	var focus string
	if tab := ui.activeTab(); tab != nil {
		focus = tab.Name
	}
	return graphs.Style{
		View: &ui.Graphs, Theme: ui.Theme,
		Profile: ui.Profile, BaseProfile: ui.BaseProfile, Focus: focus,
		Below: ui.graphBelow(), FlameUp: ui.Settings.FlameUp,
		Open: func(name string) { ui.openTab(ui.findFunc(name), true) },
	}
}

func (ui *FileUI) layoutProfileGraph(gtx layout.Context) layout.Dimensions {
	return ui.graphStyle().Layout(gtx)
}
