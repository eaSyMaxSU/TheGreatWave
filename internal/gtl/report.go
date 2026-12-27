package gtl

import (
	"strings"

	"github.com/eaSyMaxSU/TheGreatWave/internal/report"
)

func (s *Scene) Report(net *Netlist, b *report.Builder) (float64, float64) {
	read := make(map[string]bool)
	for _, gate := range net.Gates {
		for _, in := range gate.Inputs {
			if !in.IsConst {
				read[in.Name] = true
			}
		}
	}
	for _, gate := range net.Gates {
		out := gate.Outputs[0]
		item := report.Gate{Kind: gate.Kind.Name(), Output: out, LiveOut: !read[out]}
		size := len(out)
		for _, in := range gate.Inputs {
			var text strings.Builder
			writeOperand(&text, in)
			item.Inputs = append(item.Inputs, text.String())
			size += text.Len()
		}
		if !b.Take(size) {
			break
		}
		if gate.Kind == KindMux {
			item.Select, item.Data0, item.Data1 = item.Inputs[0], item.Inputs[1], item.Inputs[2]
			item.Inputs = nil
		}
		b.Gates = append(b.Gates, item)
	}
	return float64(s.Width + 2*margin), float64(s.Height + 2*margin)
}
