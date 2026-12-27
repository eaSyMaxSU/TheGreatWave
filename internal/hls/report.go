package hls

import (
	"strings"

	"github.com/eaSyMaxSU/TheGreatWave/internal/report"
)

func (s *Scene) Report(schedule *Schedule, b *report.Builder) (float64, float64, []string) {
	operand := func(op Operand) string {
		var text strings.Builder
		writeOperand(&text, op)
		return text.String()
	}
	for _, op := range schedule.Ops {
		left, right := operand(op.Left), operand(op.Right)
		if !b.Take(len(left) + len(right) + len(op.Result)) {
			break
		}
		b.Operations = append(b.Operations, report.Operation{
			Operator: string(op.Kind.Symbol()), Left: left, Right: right, Result: op.Result,
			Start: op.Cycle, Latency: op.Latency, Readable: op.Cycle + op.Latency,
		})
	}
	var warnings []string
	if s.Blocked > 0 {
		warnings = append(warnings, "A multi-cycle card obscures a dependency. Show that calculation in a separate detail view.")
	}
	return float64(s.Width + 2*margin), float64(s.Height + 2*margin), warnings
}
