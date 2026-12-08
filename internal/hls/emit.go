package hls

import (
	"github.com/eaSyMaxSU/TheGreatWave/internal/draw"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/svgw"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

const margin int64 = 8

var usageKinds = [3]Kind{KindAdd, KindMul, KindDiv}

// Write renders schedule and scene as SVG into out (replacing any existing
// contents) using indent spacing and palette s.
func Write(schedule *Schedule, scene *Scene, out []byte, indent uint8, s *scheme.Scheme) ([]byte, *errs.Error) {
	if s == nil {
		s = &scheme.Light
	}
	if schedule == nil {
		schedule = &Schedule{}
	}
	if scene == nil {
		scene = ComputeLayout(schedule)
	}
	cycles := schedule.CycleCount
	ops := len(schedule.Ops)
	cycleWord := "cycles"
	if cycles == 1 {
		cycleWord = "cycle"
	}
	opWord := "operators"
	if ops == 1 {
		opWord = "operator"
	}
	var descArr [64]byte
	descBuf := svgw.AppendU64(descArr[:0], uint64(cycles))
	descBuf = append(descBuf, ' ')
	descBuf = append(descBuf, cycleWord...)
	descBuf = append(descBuf, ", "...)
	descBuf = svgw.AppendI64(descBuf, int64(ops))
	descBuf = append(descBuf, ' ')
	descBuf = append(descBuf, opWord...)

	need := 1024 + int64(len(scene.Bands))*720 + int64(len(scene.Units))*960 + int64(len(scene.Wires))*220 + int64(len(scene.Registers))*180
	out = out[:0]
	if need > int64(cap(out)) {
		const maxCap = int64(int(^uint(0) >> 1))
		if need > maxCap {
			need = maxCap
		}
		out = make([]byte, 0, int(need))
	}

	title := "HLS schedule"
	if scene.HasTitle {
		title = scene.Title
	}

	out, idOffsets := draw.Begin(
		out,
		"tgw hls",
		scene.Width+margin*2,
		scene.Height+margin*2,
		margin,
		draw.Point{X: scene.Width, Y: scene.Height},
		title,
		string(descBuf),
		s,
	)
	out = paint(scene, out, s)
	out = draw.Finish(out, idOffsets, indent)
	return out, nil
}

func inkColor(kind Kind, s *scheme.Scheme) string {
	switch kind {
	case KindAdd, KindSub:
		return s.AddInk
	case KindMul:
		return s.MulInk
	case KindDiv:
		return s.DivInk
	default:
		return s.AddInk
	}
}

func fillColor(kind Kind, s *scheme.Scheme) string {
	switch kind {
	case KindAdd, KindSub:
		return s.AddFill
	case KindMul:
		return s.MulFill
	case KindDiv:
		return s.DivFill
	default:
		return s.AddFill
	}
}

func paint(scene *Scene, out []byte, s *scheme.Scheme) []byte {
	width := scene.Width
	for _, band := range scene.Bands {
		if band.Cycle%2 == 1 {
			out = draw.Rect(out, 0, band.Y, width, band.H, 0, s.Band)
		}
	}
	if len(scene.Bands) > 0 {
		first := scene.Bands[0]
		last := scene.Bands[len(scene.Bands)-1]
		bottom := last.Y + last.H
		out = draw.Rect(out, scene.UsageX-12, first.Y, 1, bottom-first.Y, 0, s.Rule)
		for _, band := range scene.Bands {
			out = draw.Rect(out, 0, band.Y, width, 1, 0, s.Rule)
		}
		out = draw.Rect(out, 0, bottom, width, 1, 0, s.Rule)
	}

	hasSub := false
	for i := range scene.Units {
		if scene.Units[i].Kind == KindSub {
			hasSub = true
			break
		}
	}

	var numArr [32]byte
	for _, band := range scene.Bands {
		out = cycleBadge(out, band.Cycle, band.Row, s)
		for index, kind := range usageKinds {
			count := band.Counts[index]
			x := scene.UsageX + int64(index)*(scene.CellW+4)
			glyph := Symbol(kind)
			if kind == KindAdd && hasSub {
				glyph = "±"
			}
			numBuf := append(numArr[:0], glyph...)
			numBuf = svgw.AppendU64(numBuf, uint64(count))
			label := string(numBuf)
			center := x + scene.CellW/2
			if count > 0 {
				ink := inkColor(kind, s)
				out = draw.Framed(out, x, band.Row-CellH/2, scene.CellW, CellH, CellH/2, ink, fillColor(kind, s))
				out = small(out, center, band.Row+4, 650, ink, label)
			} else {
				out = small(out, center, band.Row+4, 500, s.Quiet, label)
			}
		}
	}

	for _, wire := range scene.Wires {
		out = draw.Wire(out, wire.Points, 5, inkColor(wire.Kind, s))
	}
	for _, tag := range scene.Tags {
		tagPts := [2]draw.Point{{X: tag.X, Y: tag.Y - 2}, {X: tag.X, Y: tag.Y + 7}}
		out = draw.Wire(out, tagPts[:], 0, inkColor(tag.Kind, s))
	}
	for _, mark := range scene.Registers {
		out = draw.Framed(out, mark.X-4, mark.Y-3, 8, 8, 2, inkColor(mark.Kind, s), s.Paper)
	}
	for _, dot := range scene.Dots {
		out = draw.Circle(out, dot.X, dot.Y, 3, inkColor(dot.Kind, s))
	}
	for i := range scene.Units {
		out = card(out, &scene.Units[i], s)
	}
	for _, wire := range scene.Wires {
		out = draw.ArrowDown(out, wire.Tip.X, wire.Tip.Y, inkColor(wire.Kind, s))
	}
	for _, tag := range scene.Tags {
		ink, fill := inkColor(tag.Kind, s), fillColor(tag.Kind, s)
		out = draw.ArrowDown(out, tag.X, tag.Y+12, ink)
		out = draw.Framed(out, tag.X-tag.W/2, tag.Y+13, tag.W, 18, 9, ink, fill)
		out = small(out, tag.X, tag.Y+26, 650, ink, tag.Text)
	}
	if scene.HasTitle {
		out = draw.Heading(out, scene.Title, scene.TitleAt, 15, "")
	}
	if scene.HasFooter {
		out = draw.Heading(out, scene.Footer, scene.FooterAt, 12, s.Muted)
	}
	return out
}

func cycleBadge(out []byte, cycle uint32, row int64, s *scheme.Scheme) []byte {
	out = draw.Framed(out, 6, row-11, 32, 22, 11, s.Rule, s.Paper)
	var numArr [24]byte
	buf := svgw.AppendU64(numArr[:0], uint64(cycle))
	return small(out, 22, row+4, 650, s.Muted, string(buf))
}

func card(out []byte, unit *Unit, s *scheme.Scheme) []byte {
	ink, fill := inkColor(unit.Kind, s), fillColor(unit.Kind, s)
	out = draw.Shadow(out, unit.X, unit.Y, unit.W, unit.H, 8, s)
	out = draw.Framed(out, unit.X, unit.Y, unit.W, unit.H, 8, ink, fill)
	for _, stage := range unit.Stages {
		out = append(out, `<path d="M`...)
		out = svgw.AppendI64(out, unit.X+10)
		out = append(out, ' ')
		out = svgw.AppendI64(out, stage)
		out = append(out, `.5H`...)
		out = svgw.AppendI64(out, unit.X+unit.W-10)
		out = append(out, `" fill="none" stroke="`...)
		out = append(out, ink...)
		out = append(out, `" stroke-opacity="0.45" stroke-dasharray="4 4"/>`...)
	}
	middle := unit.Y + BoxH/2
	out = draw.Circle(out, unit.X+8+Badge, middle, Badge, ink)
	out = draw.Text(out, draw.TextStyle{
		X:      unit.X + 8 + Badge,
		Y:      middle + 5,
		Anchor: "middle",
		Size:   15,
		Weight: 700,
		Fill:   s.Paper,
	}, Symbol(unit.Kind))

	x := unit.X + ExprX
	out = draw.Text(out, draw.TextStyle{
		X:      x,
		Y:      middle + 4,
		Anchor: "start",
		Size:   12,
	}, unit.Expr)

	x += unit.ExprW + Space
	out = draw.Text(out, draw.TextStyle{
		X:      x,
		Y:      middle + 4,
		Anchor: "start",
		Size:   12,
		Fill:   s.Tick,
	}, "\u2192")

	x += Arrow
	out = draw.Text(out, draw.TextStyle{
		X:      x,
		Y:      middle + 4,
		Anchor: "start",
		Size:   12,
		Weight: 700,
		Fill:   ink,
	}, unit.Result)

	if unit.Latency > 1 {
		var numArr [32]byte
		buf := svgw.AppendU64(numArr[:0], uint64(unit.Latency))
		buf = append(buf, " cycles"...)
		out = draw.Text(out, draw.TextStyle{
			X:      unit.X + unit.W - 12,
			Y:      unit.Y + unit.H - 12,
			Anchor: "end",
			Size:   10,
			Weight: 600,
			Fill:   ink,
		}, string(buf))
	}
	return out
}

func small(out []byte, x, y int64, weight uint16, fill, value string) []byte {
	return draw.Text(out, draw.TextStyle{
		X:      x,
		Y:      y,
		Anchor: "middle",
		Size:   11,
		Weight: weight,
		Fill:   fill,
	}, value)
}
