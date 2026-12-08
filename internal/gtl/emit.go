package gtl

import (
	"github.com/eaSyMaxSU/TheGreatWave/internal/draw"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/svgw"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

const margin int64 = 8

// Write renders net and its precomputed scene as SVG into out (clearing any
// existing contents while reusing capacity), with optional indentation and
// color scheme (defaulting to scheme.Light when nil).
func Write(net *Netlist, scene *Scene, out []byte, indent uint8, s *scheme.Scheme) ([]byte, *errs.Error) {
	if s == nil {
		s = &scheme.Light
	}
	if net == nil {
		net = &Netlist{}
	}
	if scene == nil {
		scene = ComputeLayout(net)
	}
	gates := len(net.Gates)
	noun := "gates"
	if gates == 1 {
		noun = "gate"
	}
	var descArr [32]byte
	descBuf := svgw.AppendI64(descArr[:0], int64(gates))
	descBuf = append(descBuf, ' ')
	descBuf = append(descBuf, noun...)
	need := 1024 + int64(len(scene.Gates))*640 + int64(len(scene.Wires))*140 + int64(len(scene.Pills))*256 + int64(len(scene.Nets))*128
	out = out[:0]
	if need > int64(cap(out)) {
		const maxCap = int64(int(^uint(0) >> 1))
		if need > maxCap {
			need = maxCap
		}
		out = make([]byte, 0, int(need))
	}
	title := "Gate netlist"
	if scene.HasTitle {
		title = scene.Title
	}
	out, idOffsets := draw.Begin(
		out,
		"tgw gtl",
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

func paint(scene *Scene, out []byte, s *scheme.Scheme) []byte {
	for _, path := range scene.Wires {
		out = draw.Wire(out, path, 5, s.Wire)
	}
	for _, p := range scene.Dots {
		out = draw.Circle(out, p.X, p.Y, 3, s.Wire)
	}
	for i := range scene.Gates {
		gate := &scene.Gates[i]
		out = draw.OutlineShadow(out, func(buf []byte) []byte {
			return pushShape(buf, gate.Kind, gate.X, gate.Y+2, gate.W, gate.H)
		}, s)
	}
	for i := range scene.Gates {
		out = symbol(out, &scene.Gates[i], s)
	}
	for i := range scene.Pills {
		out = tag(out, &scene.Pills[i], s)
	}
	for i := range scene.Nets {
		label := &scene.Nets[i]
		out = draw.Text(out, draw.TextStyle{
			X:      label.X,
			Y:      label.Y,
			Anchor: "start",
			Size:   10,
			Weight: 500,
			Fill:   s.Muted,
		}, label.Text)
	}
	if scene.HasTitle {
		out = draw.Heading(out, scene.Title, scene.TitleAt, 15, "")
	}
	if scene.HasFooter {
		out = draw.Heading(out, scene.Footer, scene.FooterAt, 12, s.Muted)
	}
	return out
}

func symbol(out []byte, gate *Symbol, s *scheme.Scheme) []byte {
	x, y, w, h := gate.X, gate.Y, gate.W, gate.H
	out = draw.Outline(out, func(buf []byte) []byte {
		return pushShape(buf, gate.Kind, x, y, w, h)
	}, s.GateFill, s.GateInk)
	if gate.Kind == KindXor || gate.Kind == KindXnor {
		out = draw.Outline(out, func(d []byte) []byte {
			d = append(d, 'M')
			d = appendPair(d, x-1, y+h)
			d = append(d, 'Q')
			d = appendPair(d, x-1+(w-8)*3/10, y+h/2)
			d = append(d, ' ')
			d = appendPair(d, x-1, y)
			return d
		}, "none", s.GateInk)
	}
	if gate.Kind.Invert() {
		out = draw.Ring(out, x+w+bubbleRadius, y+h/2, bubbleRadius, s.Paper, s.GateInk)
	}
	var center int64
	switch gate.Kind {
	case KindNot:
		center = x + w*2/5
	case KindMux:
		center = x + w/2 + 2
	case KindXor, KindXnor:
		center = x + 8 + (w-8)/2
	case KindOr, KindNor:
		center = x + w/2
	default:
		center = x + w*9/20
	}
	out = draw.Text(out, draw.TextStyle{
		X:      center,
		Y:      y + h/2 + 4,
		Anchor: "middle",
		Size:   10,
		Weight: 700,
		Fill:   s.GateInk,
	}, gate.Label)
	for bit, row := range gate.Data {
		label := "1"
		if bit == 0 {
			label = "0"
		}
		out = draw.Text(out, draw.TextStyle{
			X:      x + 6,
			Y:      row + 3,
			Anchor: "start",
			Size:   9,
			Weight: 600,
			Fill:   s.Tick,
		}, label)
	}
	return out
}

func pushShape(d []byte, kind Kind, x, y, w, h int64) []byte {
	mid := y + h/2
	switch kind {
	case KindAnd, KindNand:
		r := h / 2
		d = append(d, 'M')
		d = appendPair(d, x, y)
		d = append(d, 'H')
		d = svgw.AppendI64(d, x+w-r)
		d = append(d, 'A')
		d = appendPair(d, r, r)
		d = append(d, " 0 0 1 "...)
		d = appendPair(d, x+w-r, y+h)
		d = append(d, 'H')
		d = svgw.AppendI64(d, x)
		return append(d, 'Z')
	case KindOr, KindNor, KindXor, KindXnor:
		left := x
		if kind == KindXor || kind == KindXnor {
			left = x + 8
		}
		span := x + w - left
		d = append(d, 'M')
		d = appendPair(d, left, y)
		d = append(d, 'Q')
		d = appendPair(d, left+span*3/5, y)
		d = append(d, ' ')
		d = appendPair(d, x+w, mid)
		d = append(d, 'Q')
		d = appendPair(d, left+span*3/5, y+h)
		d = append(d, ' ')
		d = appendPair(d, left, y+h)
		d = append(d, 'Q')
		d = appendPair(d, left+span*3/10, mid)
		d = append(d, ' ')
		d = appendPair(d, left, y)
		return append(d, 'Z')
	case KindNot:
		d = append(d, 'M')
		d = appendPair(d, x, y)
		d = append(d, 'L')
		d = appendPair(d, x+w, mid)
		d = append(d, 'L')
		d = appendPair(d, x, y+h)
		return append(d, 'Z')
	case KindMux:
		slant := h / 5
		d = append(d, 'M')
		d = appendPair(d, x, y)
		d = append(d, 'L')
		d = appendPair(d, x+w, y+slant)
		d = append(d, 'L')
		d = appendPair(d, x+w, y+h-slant)
		d = append(d, 'L')
		d = appendPair(d, x, y+h)
		return append(d, 'Z')
	}
	return d
}

func appendPair(d []byte, x, y int64) []byte {
	d = svgw.AppendI64(d, x)
	d = append(d, ' ')
	return svgw.AppendI64(d, y)
}

func tag(out []byte, pill *Pill, s *scheme.Scheme) []byte {
	var ink, fill string
	switch pill.Role {
	case RoleInput:
		ink, fill = s.InInk, s.InFill
	case RoleConst:
		ink, fill = s.Tick, s.HatchFill
	case RoleOutput:
		ink, fill = s.OutInk, s.OutFill
	}
	out = draw.Framed(
		out,
		pill.X,
		pill.Y-pillHeight/2,
		pill.W,
		pillHeight,
		pillHeight/2,
		ink,
		fill,
	)
	return draw.Text(out, draw.TextStyle{
		X:      pill.X + pill.W/2,
		Y:      pill.Y + 4,
		Anchor: "middle",
		Size:   11,
		Weight: 650,
		Fill:   ink,
	}, pill.Text)
}
