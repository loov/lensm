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

type costScale struct {
	cpu, mode string
	max       float64
	known     bool
}

func (ui Style) measureCosts() (float64, bool) {
	scale := &ui.scale
	if scale.cpu != ui.CPU || scale.mode != ui.Cost {
		*scale = costScale{cpu: ui.CPU, mode: ui.Cost}
		for i := range ui.Insts {
			if v, ok := ui.cost(i); ok {
				scale.known = true
				scale.max = max(scale.max, v)
			}
		}
	}
	return scale.max, scale.known
}

func (ui Style) cost(i int) (float64, bool) {
	ix := &ui.Code.Insts[i]
	if ix.Text == "" {
		return 0, false
	}
	switch ui.Cost {
	case "size":
		return float64(ix.Size), ix.Size > 0
	case "memory":
		e := ix.Effects
		return 1, e != nil && (e.Load || e.Store)
	}
	p := ui.Analysis().Costs(ui.CPU)[i]
	switch ui.Cost {
	case "latency":
		return float64(p.Latency), p.Known && p.HasLatency
	case "throughput":
		return p.TP, p.Known && !p.NoTP
	case "uops":
		return float64(p.Uops), p.Known && !p.NoUops
	}
	return 0, false
}

func (ui Style) layoutCost(gtx layout.Context, c codeColumns, i, top int) {
	value, ok := ui.cost(i)
	if !ok {
		return
	}
	col := ui.Theme.Colors.Accent
	var label string
	switch ui.Cost {
	case "latency":
		label = "lat " + latencyLabel(ui.Analysis().Costs(ui.CPU)[i].Perf) + "c"
	case "throughput":
		label = "tp " + strconv.FormatFloat(value, 'g', 3, 64)
	case "uops":
		label = uopsLabel(int(value))
	case "size":
		label = strconv.Itoa(int(value)) + " B"
	case "memory":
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
		fraction = float32(value / c.maxCost)
	}
	ui.layoutBarLabel(gtx, c.cost, top, c.lineHeight, fraction, col, label)
}
