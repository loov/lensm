package codeview

import (
	"fmt"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/gui"
)

func chain(p analysis.CriticalPath) (title, value string) {
	if p.Incomplete != "" {
		return "Critical path", "Incomplete dependency information for " + p.Incomplete
	}
	if p.Count == 0 {
		return "Critical path", "Select instructions in one basic block"
	}
	if p.Timed == p.Count {
		title = "Critical path"
		value = fmt.Sprintf("≈%s · %s", gui.Plural(p.Cycles, "cycle"), gui.Plural(len(p.Rows), "instruction"))
		if p.Upper {
			value += " · includes bounds"
		}
		if p.Fallback {
			value += " · form estimates"
		}
	} else {
		title = "Longest chain"
		value = fmt.Sprintf("%d of %s · %d/%d latencies", len(p.Rows), gui.Plural(p.Count, "instruction"), p.Timed, p.Count)
	}
	if p.Loop {
		title += " · one loop pass"
	} else if p.Truncated {
		title += " · first block only"
	}
	return title, value
}

func portDemand(p analysis.CriticalPath) string {
	if p.Group == "" {
		return ""
	}
	text := fmt.Sprintf("%.2f cycles on %s", p.Pressure, p.Group)
	if p.Ports != p.Count {
		text += fmt.Sprintf(" (%d/%d)", p.Ports, p.Count)
	}
	return text
}

func pathLabel(p analysis.CriticalPath) string {
	title, text := chain(p)
	if p.Count > 0 {
		text = title + "  " + text
	}
	if demand := portDemand(p); demand != "" {
		text += "     Port demand  " + demand
	}
	return text
}
