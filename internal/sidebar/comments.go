package sidebar

import (
	"fmt"
	"path/filepath"

	"gioui.org/layout"
	"gioui.org/widget"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/gui"
)

type Comments struct {
	list  gui.ClickList
	clear widget.Clickable
	armed []comments.Record
}

func (p *Comments) Layout(gtx layout.Context, th *gui.Theme, store *comments.Store, open func(comments.Coord), changed func(error)) layout.Dimensions {
	records := store.All()
	if i, ok := p.list.Clicked(gtx); ok && i < len(records) {
		c := records[i].Coord
		open(c)
	}
	// Clearing takes two clicks; moving off the button cancels.
	if !p.clear.Hovered() {
		p.armed = nil
	}
	for p.clear.Clicked(gtx) {
		if p.armed == nil {
			p.armed = records
		} else {
			changed(store.ClearBuffered(p.armed))
			records = store.All()
			p.armed = nil
		}
	}
	var clear layout.Widget
	if len(records) > 0 {
		text := "Clear all"
		if p.armed != nil {
			text = "Click again to clear"
		}
		clear = gui.Button{Theme: th, Clickable: &p.clear, Text: text}.Layout
	}
	return gui.PanelFrame{Theme: th, Title: "COMMENTS", Action: clear}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if len(records) == 0 {
			return gui.PanelNote(th, "No comments yet. Double-click a line in the code to add one.")(gtx)
		}
		return p.list.Layout(gtx, th, len(records), -1, func(i int) (string, string) {
			rec := records[i]
			_, name := gui.SplitPackage(rec.Function)
			where := name
			switch rec.View {
			case comments.ViewSource:
				where = fmt.Sprintf("%s  %s:%d", name, filepath.Base(rec.File), rec.Line)
			default:
				where = fmt.Sprintf("%s  %s", name, comments.FormatPC(rec.PC))
			}
			return rec.Text, where
		})
	})
}
