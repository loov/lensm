package codeview

import (
	"slices"
	"strconv"

	"gioui.org/layout"
)

type costOption struct{ Key, Label string }

// Costs pairs stable settings keys with the labels shown in the menu.
var Costs = []costOption{
	{"", "Profile only"},
	{"latency", "Latency (cycles)"},
	{"throughput", "Reciprocal throughput (cycles/inst)"},
	{"uops", "Micro-ops"},
	{"size", "Size (bytes)"},
	{"memory", "Memory access"},
}

func CostIndex(key string) int {
	return slices.IndexFunc(Costs, func(i costOption) bool { return i.Key == key })
}

// Defer formatting until layout. Measuring the scale visits every row.
type costCell struct {
	value  float64
	format func(float64) string
}

func (ui Style) cost(i int) (costCell, bool) {
	ix := &ui.Code.Insts[i]
	if ix.Text == "" {
		return costCell{}, false
	}
	var p instPerf
	if i < len(ui.hl.perf) {
		p = ui.hl.perf[i]
	}
	switch ui.Cost {
	case "latency":
		return costCell{float64(p.Latency), func(v float64) string { return "lat " + strconv.Itoa(int(v)) + "c" }}, p.ok && p.Latency > 0
	case "throughput":
		return costCell{p.TP, func(v float64) string { return "tp " + strconv.FormatFloat(v, 'g', 3, 64) }}, p.ok && p.TP > 0
	case "uops":
		return costCell{float64(p.Uops), func(v float64) string { return uopsLabel(int(v)) }}, p.ok
	case "size":
		return costCell{float64(ix.Size), func(v float64) string { return strconv.Itoa(int(v)) + " B" }}, ix.Size > 0
	case "memory":
		e := ix.Effects
		return costCell{value: 1}, e != nil && (e.Load || e.Store)
	}
	return costCell{}, false
}

func (ui Style) layoutCost(gtx layout.Context, c codeColumns, i, top int) {
	cell, ok := ui.cost(i)
	if !ok {
		return
	}
	col := ui.Theme.Colors.Accent
	var label string
	if cell.format != nil {
		label = cell.format(cell.value)
	} else {
		e := ui.Code.Insts[i].Effects
		switch {
		case e.Load && e.Store:
			label = "R+W"
		case e.Load:
			label, col = "read", ui.Theme.Colors.Marks.Reload
		case e.Store:
			label, col = "write", ui.Theme.Colors.Marks.Spill
		}
	}
	var fraction float32
	if c.maxCost > 0 {
		fraction = float32(cell.value / c.maxCost)
	}
	ui.layoutBarLabel(gtx, c.cost, top, c.lineHeight, fraction, col, label)
}
