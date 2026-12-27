package wave

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/eaSyMaxSU/TheGreatWave/internal/report"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
	"github.com/eaSyMaxSU/TheGreatWave/internal/width"
)

func (l *Layout) Report(doc *Doc, b *report.Builder) (float64, float64, []string) {
	bricks := 2 * float64(doc.HScale)
	start := float64(doc.XMin) / bricks
	b.Window = &report.Window{Start: start, End: start + l.xmax/bricks, Scale: doc.HScale}
	for _, edge := range doc.Edges {
		if !b.Take(len(edge.From) + len(edge.To) + len(edge.Shape) + len(edge.Label)) {
			break
		}
		b.Edges = append(b.Edges, report.Edge{From: edge.From, To: edge.To, Shape: edge.Shape, Label: edge.Label})
	}
	for _, lane := range doc.Lanes {
		if lane.Body.Kind == scan.BodyNone && !lane.HasNode && strings.TrimSpace(lane.Name) == "" {
			continue
		}
		size := len(lane.Name) + len(lane.Body.Text) + len(lane.Node)
		for _, label := range lane.Data {
			size += len(label) + 3
		}
		if !b.Take(size) {
			continue
		}
		item := report.Lane{Name: lane.Name, Period: lane.Period, Phase: lane.Phase, Nodes: lane.Node, Data: slices.Clone(lane.Data)}
		if lane.Body.Kind == scan.BodyPath {
			item.Path = lane.Body.Text
		} else {
			item.Wave = lane.Body.Text
		}
		b.Lanes = append(b.Lanes, item)
	}
	var warnings []string
	if count := l.compressed(doc, 0.8); count != 0 {
		hint := "Keep the original and add a labeled detail view of the affected cycles."
		if scale := fittingScale(doc, l); scale != 0 {
			hint = fmt.Sprintf("Try @scale %d to fit the labels.", scale)
		}
		warnings = append(warnings, fmt.Sprintf("Bus labels below 80%% of natural width: %d. %s", count, hint))
	}
	return math.Round(l.width*1000) / 1000, float64(l.height), warnings
}

func (l *Layout) compressed(doc *Doc, ratio float64) int {
	count := 0
	for i := range l.waves {
		w, lane := &l.waves[i], &doc.Lanes[i]
		dx := fracDX(lane.Phase, doc.XMin)
		for j, mx := range w.markers {
			if w.unseen+j >= len(lane.Data) {
				break
			}
			if mx+dx >= 0 && mx+dx <= l.xmax*float64(scan.XS) && labelRoom(w.markerWidths[j]) < ratio*width.TextWidth(lane.Data[w.unseen+j], 12) {
				count++
			}
		}
	}
	return count
}

// Only try wider scales when they preserve the time window and symbol grid.
// Reuse the compiler's actual marker spans, including bus transition offsets.
func fittingScale(doc *Doc, l *Layout) int32 {
	if doc.XMin != 0 || doc.XMaxCfg != scan.NewDoc().XMaxCfg || l.width >= 2400 {
		return 0
	}
	for _, lane := range doc.Lanes {
		if lane.Phase != 0 || lane.Period != math.Trunc(lane.Period) || strings.Contains(lane.Body.Text, "<") {
			return 0
		}
	}
	candidate := *doc
	for candidate.HScale++; candidate.HScale <= 100; candidate.HScale++ {
		wider, err := computeLayout(&candidate)
		if err != nil || wider.width > 2400 {
			break
		}
		if wider.compressed(&candidate, 1) == 0 {
			return candidate.HScale
		}
	}
	return 0
}
