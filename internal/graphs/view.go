// Package graphs draws call and flame graphs for a profile.
package graphs

import (
	"gioui.org/widget"

	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type View struct {
	calls, profileGraph callGraph
	flame               flameGraph
	Tools               graphTools
	Full                bool
	FullBtn             widget.Clickable
	FullTip             gui.Tooltip
}

type Style struct {
	*View
	Theme                *gui.Theme
	Profile, BaseProfile *pprof.Profile
	Focus                string
	Below, FlameUp       bool
	Open                 func(string)
}

// ResetProfile releases graph data while keeping display preferences.
func (v *View) ResetProfile() {
	v.calls, v.profileGraph, v.flame = callGraph{}, callGraph{}, flameGraph{}
	t := &v.Tools
	t.matches, t.focus = nil, ""
	t.diff, t.diffOf, t.diffBase = nil, nil, nil
	t.view, t.viewOf, t.viewFocus = nil, nil, ""
}
