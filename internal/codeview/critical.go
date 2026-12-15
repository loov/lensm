package codeview

import (
	"fmt"

	"loov.dev/lensm/internal/analysis"
)

func chain(p analysis.CriticalPath) (title, value string) {
	if p.Incomplete != "" {
		return "Critical path", "Incomplete dependency information for " + p.Incomplete
	}
	if p.Count == 0 {
		return "Critical path", "Select instructions in one basic block"
	}
	if p.Timed == p.Count {
		value = fmt.Sprintf("≈%d cycles · %d instructions", p.Cycles, len(p.Rows))
		if p.Upper {
			value += " · includes bounds"
		}
		if p.Fallback {
			value += " · form estimates"
		}
		return "Critical path", value
	}
	return "Longest chain", fmt.Sprintf("%d of %d instructions · %d/%d latencies", len(p.Rows), p.Count, p.Timed, p.Count)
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
