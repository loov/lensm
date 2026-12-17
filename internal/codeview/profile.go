package codeview

import (
	"fmt"
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"loov.dev/lensm/internal/analysis"
)

func (ui *UI) Analysis() *analysis.Function {
	if ui.analysis == nil || ui.analysis.Code() != ui.Code {
		ui.analysis = analysis.New(ui.Code)
		ui.scale = costScale{}
		ui.hl.widths = markWidths{}
	}
	return ui.analysis
}

// layoutProfileRow draws row i's samples: a call's time below it in
// the accent colour, or else the time in the instruction itself.
func (ui Style) layoutProfileRow(gtx layout.Context, c codeColumns, rows *analysis.Samples, i, top int) {
	if rows.Below[i] > rows.Flat[i] {
		ui.layoutHeat(gtx, c.profile, top, c.lineHeight, rows.Below[i], rows.MaxBelow, ui.Theme.Colors.Accent, "↳")
		return
	}
	ui.layoutHeat(gtx, c.profile, top, c.lineHeight, rows.Flat[i], rows.MaxFlat, ui.Theme.Colors.Marks.Alloc, "")
}

// layoutHeat draws v as a bar of col growing left from the lane's
// right edge, as long as v is of most, with v's share of the profile,
// after prefix, over it.
func (ui Style) layoutHeat(gtx layout.Context, lane bounds, top, height int, v, most int64, col color.NRGBA, prefix string) {
	if v <= 0 || most <= 0 || ui.Profile.Total <= 0 {
		return
	}
	ui.layoutBarLabel(gtx, lane, top, height, float32(v)/float32(most), col, prefix+ProfilePercent(v, ui.Profile.Total))
}

func (ui Style) layoutBarLabel(gtx layout.Context, lane bounds, top, height int, frac float32, col color.NRGBA, label string) {
	right := int(lane.Max)
	if frac > 0 {
		col.A = uint8(0x18 + 0x50*frac)
		inset := height / 10
		left := right - max(int(float32(lane.Width())*frac), 2)
		paint.FillShape(gtx.Ops, col, clip.Rect{Min: image.Pt(left, top+inset), Max: image.Pt(right, top+height-inset)}.Op())
	}

	text := sourceLine{Text: label, TextHeight: ui.TextHeight * 0.85, Color: ui.Theme.Colors.Text}
	text.TopLeft = image.Pt(right-glyphWidth(gtx, ui.Theme.Theme, text)-height/4, top+height/12)
	text.Layout(ui.Theme.Theme, gtx)
}

// ProfilePercent spells v of a positive total for a narrow lane.
func ProfilePercent(v, total int64) string {
	p := 100 * float64(v) / float64(total)
	if p > 0 && p < 0.1 {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", p)
}

// layoutSourceHeat draws the samples of each source line, with what
// its calls take, in the lane left of the source.
func (ui Style) layoutSourceHeat(gtx layout.Context, c codeColumns, rows *analysis.Samples) {
	if c.sourceProfile.Width() == 0 {
		return
	}
	top := int(ui.src.Offset)
	for row := range sourceRows(ui.Code, ui.noteRows()) {
		rowTop := top
		top += c.lineHeight
		if row.kind != sourceRowLine || rowTop+c.lineHeight < 0 || rowTop > gtx.Constraints.Max.Y {
			continue
		}
		src := ui.Code.Source[row.file]
		v := rows.Line(src.File, src.Blocks[row.block].From+row.off)
		ui.layoutHeat(gtx, c.sourceProfile, rowTop, c.lineHeight, v, rows.MaxLine, ui.Theme.Colors.Marks.Alloc, "")
	}
}

// A pinned instruction can outlive its tab.
func (s *Inspector) ResetProfile() {
	if s.shown.fn != nil {
		s.shown.fn.Samples(nil)
	}
}
