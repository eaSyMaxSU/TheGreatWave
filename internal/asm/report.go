package asm

import (
	"slices"

	"github.com/eaSyMaxSU/TheGreatWave/internal/report"
)

func (s *Scene) Report(chart *Chart, b *report.Builder) (float64, float64) {
	for _, state := range chart.States {
		if !b.Take(len(state.Name)) {
			break
		}
		item := report.State{Name: state.Name}
		for _, line := range state.Outputs {
			if !b.Take(len(line.Text)) {
				break
			}
			item.Outputs = append(item.Outputs, line.Text)
		}
		switch state.Exit.Kind {
		case ExitLink:
			if b.Take(len(state.Exit.Link.Target)) {
				item.Exits = []report.Exit{{Target: state.Exit.Link.Target}}
			}
		case ExitDecision:
			collectExits(b, &item, state.Exit.Decision, nil, 0)
		}
		b.States = append(b.States, item)
	}
	return float64(s.Width + 2*margin), float64(s.Height + 2*margin)
}

func collectExits(b *report.Builder, state *report.State, d *Decision, path []report.Test, size int) {
	for value, arm := range []*Branch{&d.Zero, &d.One} {
		if b.Omitted {
			return
		}
		tests := append(path, report.Test{Condition: d.Condition, Value: value, Output: arm.Cond})
		n := size + len(d.Condition) + len(arm.Cond) + 32
		if arm.Next.Kind == NextDecision {
			collectExits(b, state, arm.Next.Decision, tests, n)
		} else if b.Take(n + len(arm.Next.Link.Target)) {
			state.Exits = append(state.Exits, report.Exit{Tests: slices.Clone(tests), Target: arm.Next.Link.Target})
		}
	}
}
