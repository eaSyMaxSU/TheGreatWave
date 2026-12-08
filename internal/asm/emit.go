package asm

import (
	"github.com/eaSyMaxSU/TheGreatWave/internal/draw"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/svgw"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

const margin = int64(8)

// Write renders chart and its precomputed scene into out as SVG using scheme s.
func Write(chart *Chart, scene *Scene, out []byte, indent uint8, s *scheme.Scheme) ([]byte, *errs.Error) {
	if s == nil {
		s = &scheme.Light
	}
	if chart == nil {
		chart = &Chart{}
	}
	if scene == nil {
		scene = ComputeLayout(chart)
	}

	states := len(chart.States)
	noun := "states"
	if states == 1 {
		noun = "state"
	}
	var descArr [256]byte
	descBuf := svgw.AppendI64(descArr[:0], int64(states))
	descBuf = append(descBuf, ' ')
	descBuf = append(descBuf, noun...)
	for _, state := range chart.States {
		descBuf = append(descBuf, "; "...)
		descBuf = append(descBuf, state.Name...)
	}

	need := 1024 + int64(len(scene.Nodes))*640 + int64(len(scene.Paths))*140 + int64(len(scene.Digits))*96
	out = out[:0]
	if need > int64(cap(out)) {
		const maxCap = int64(int(^uint(0) >> 1))
		if need > maxCap {
			need = maxCap
		}
		out = make([]byte, 0, int(need))
	}

	title := "ASM chart"
	if scene.HasTitle {
		title = scene.Title
	}
	out, idOffsets := draw.Begin(
		out,
		"tgw asm",
		scene.Width+margin*2,
		scene.Height+margin*2,
		margin,
		draw.Point{X: scene.Width, Y: scene.Height},
		title,
		string(descBuf),
		s,
	)

	var trimArr [16]draw.Point
	trimBuf := trimArr[:0]
	for _, p := range scene.Paths {
		if p.Arrow {
			trimBuf = trimmedInto(p.Points, trimBuf)
			out = draw.Wire(out, trimBuf, 6, s.Wire)
		} else {
			out = draw.Wire(out, p.Points, 6, s.Wire)
		}
	}
	for _, dot := range scene.Dots {
		out = draw.Circle(out, dot.X, dot.Y, 3, s.Wire)
	}
	for _, node := range scene.Nodes {
		out = writeShape(out, node, s)
	}
	for _, p := range scene.Paths {
		if p.Arrow {
			n := len(p.Points)
			out = draw.Arrow(out, p.Points[n-2], p.Points[n-1], s.Wire)
		}
	}
	for _, node := range scene.Nodes {
		out = writeLabel(out, node, s)
	}
	for _, d := range scene.Digits {
		out = writeExitDigit(out, d, s)
	}
	if scene.HasTitle {
		out = draw.Heading(out, scene.Title, scene.TitleAt, 15, "")
	}
	if scene.HasFooter {
		out = draw.Heading(out, scene.Footer, scene.FooterAt, 12, s.Muted)
	}
	return draw.Finish(out, idOffsets, indent), nil
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func signum64(v int64) int64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

func trimmedInto(points []draw.Point, buf []draw.Point) []draw.Point {
	buf = append(buf[:0], points...)
	n := len(buf)
	if n >= 2 {
		a, b := buf[n-2], buf[n-1]
		dx := b.X - a.X
		dy := b.Y - a.Y
		back := min(int64(6), abs64(dx)+abs64(dy))
		buf[n-1] = draw.Point{
			X: b.X - signum64(dx)*back,
			Y: b.Y - signum64(dy)*back,
		}
	}
	return buf
}

func writeShape(out []byte, node Node, s *scheme.Scheme) []byte {
	x, y, w, h := node.X, node.Y, node.W, node.H
	switch node.Kind {
	case KindState:
		out = draw.Shadow(out, x, y, w, h, 6, s)
		if node.Head >= len(node.Lines) {
			out = draw.Framed(out, x, y, w, h, 6, s.GateInk, s.GateInk)
		} else {
			out = draw.Framed(out, x, y, w, h, 6, s.GateInk, s.GateFill)
			header := Header + int64(max(node.Head, 1)-1)*lineHeight
			out = draw.Rect(out, x+1, y+1, w-2, header-1, 5, s.GateInk)
			out = draw.Rect(out, x+1, y+header-6, w-2, 6, 0, s.GateInk)
		}
	case KindCond:
		rx := min(h/2, 14)
		out = draw.Shadow(out, x, y, w, h, rx, s)
		out = draw.Framed(out, x, y, w, h, rx, s.InInk, s.InFill)
	case KindDiamond:
		cx := x + w/2
		cy := y + h/2
		shadow := [4]draw.Point{
			{X: cx, Y: y + 2},
			{X: x + w, Y: cy + 2},
			{X: cx, Y: y + h + 2},
			{X: x, Y: cy + 2},
		}
		out = append(out, `<polygon points="`...)
		for i, pt := range shadow {
			if i > 0 {
				out = append(out, ' ')
			}
			out = svgw.AppendI64(out, pt.X)
			out = append(out, ',')
			out = svgw.AppendI64(out, pt.Y)
		}
		out = append(out, `" fill="`...)
		out = append(out, s.Shadow...)
		out = append(out, `" fill-opacity="0.12"/>`...)
		pts1 := [4]draw.Point{{X: cx, Y: y}, {X: x + w, Y: cy}, {X: cx, Y: y + h}, {X: x, Y: cy}}
		out = draw.Polygon(out, pts1[:], s.DivInk)
		pts2 := [4]draw.Point{{X: cx, Y: y + 2}, {X: x + w - 3, Y: cy}, {X: cx, Y: y + h - 2}, {X: x + 3, Y: cy}}
		out = draw.Polygon(out, pts2[:], s.DivFill)
	}
	return out
}

func writeLabel(out []byte, node Node, s *scheme.Scheme) []byte {
	if len(node.Lines) == 0 {
		return out
	}
	x := node.X + node.W/2
	writeLine := func(y int64, weight uint16, fill string, value string) {
		out = draw.Text(out, draw.TextStyle{
			X:      x,
			Y:      y,
			Anchor: "middle",
			Size:   12,
			Weight: weight,
			Fill:   fill,
		}, value)
	}
	switch node.Kind {
	case KindState:
		for index, val := range node.Lines {
			if index < node.Head {
				y := node.Y + 16 + int64(index)*lineHeight
				writeLine(y, 700, s.Paper, val)
			} else {
				header := Header + int64(max(node.Head, 1)-1)*lineHeight
				body := node.H - header
				count := int64(len(node.Lines) - node.Head)
				top := node.Y + header + (body-count*lineHeight)/2
				y := top + 12 + int64(index-node.Head)*lineHeight
				writeLine(y, 0, "", val)
			}
		}
	case KindCond, KindDiamond:
		count := int64(len(node.Lines))
		padY := (node.H - count*lineHeight) / 2
		fill := ""
		if node.Kind == KindCond {
			fill = s.InInk
		}
		for index, val := range node.Lines {
			writeLine(node.Y+padY+12+int64(index)*lineHeight, 600, fill, val)
		}
	}
	return out
}

func writeExitDigit(out []byte, d Digit, s *scheme.Scheme) []byte {
	anchor := "start"
	if d.End {
		anchor = "end"
	}
	return draw.Text(out, draw.TextStyle{
		X:      d.X,
		Y:      d.Y,
		Anchor: anchor,
		Size:   11,
		Weight: 700,
		Fill:   s.DivInk,
	}, d.Text)
}
