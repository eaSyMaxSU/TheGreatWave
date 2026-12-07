package asm

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/eaSyMaxSU/TheGreatWave/internal/draw"
	"github.com/eaSyMaxSU/TheGreatWave/internal/width"
)

const (
	fontSize   = 12.0
	lineHeight = int64(16)
	gap        = int64(16)
	hGap       = int64(24)
	blockGap   = int64(40)
	// clear is the margin from the bottom of a block to its first outgoing row,
	// between rows, and from the last row to where a wire turns into the next state.
	clear       = int64(12)
	rowStep     = int64(8)
	approach    = int64(14)
	Header      = int64(24) // Height of a state's name header.
	pad         = int64(8)
	channelStep = int64(14)
	outset      = int64(16)
)

// Kind distinguishes the three visual node shapes in an ASM chart.
type Kind uint8

const (
	KindState Kind = iota
	KindDiamond
	KindCond
)

// Node is a positioned box or diamond in the ASM scene.
type Node struct {
	Kind  Kind
	X     int64
	Y     int64
	W     int64
	H     int64
	Lines []string
	// Head is the count of leading lines that name a state; the rest are its outputs.
	Head int
}

// Seg is a single orthogonal wire segment.
type Seg struct {
	X0    int64
	Y0    int64
	X1    int64
	Y1    int64
	Arrow bool
}

// Digit is a binary branch label ("0" or "1") next to a decision diamond.
type Digit struct {
	Text string
	X    int64
	Y    int64
	End  bool
}

// Polyline is a sequence of connected wire points, optionally ending in an arrowhead.
type Polyline struct {
	Points []draw.Point
	Arrow  bool
}

// Scene holds the computed integer layout of an ASM chart.
type Scene struct {
	Nodes     []Node
	Segs      []Seg
	Paths     []Polyline
	Dots      []draw.Point
	Digits    []Digit
	HasTitle  bool
	Title     string
	HasFooter bool
	Footer    string
	TitleAt   draw.Point
	FooterAt  draw.Point
	Width     int64
	Height    int64
}

type piece struct {
	nodes  []Node
	segs   []Seg
	exits  []port
	digits []Digit
	attach draw.Point
}

type port struct {
	x      int64
	y      int64
	target int
	spine  bool
}

type block struct {
	nodes  []Node
	segs   []Seg
	digits []Digit
	exits  []port
	entryY int64
	bottom int64
}

// ComputeLayout computes the integer pixel layout for chart.
func ComputeLayout(chart *Chart) *Scene {
	if chart == nil || len(chart.States) == 0 {
		return emptyScene(chart)
	}
	names := make(map[string]int, len(chart.States))
	for index, state := range chart.States {
		names[state.Name] = index
	}
	blocks := make([]block, len(chart.States))
	for i, state := range chart.States {
		blocks[i] = layoutBlock(state, names)
	}

	y := int64(24)
	for index := range blocks {
		b := &blocks[index]
		bottom := blockBottom(b)
		translateBlock(b, 0, y)
		b.entryY = y
		b.bottom = y + bottom
		var rows int64
		for _, exit := range b.exits {
			if !straight(exit, index) {
				rows++
			}
		}
		y = b.bottom + max(blockGap, clear+max(rows-1, 0)*rowStep+10+approach)
	}

	var segs []Seg
	if len(blocks) > 0 {
		segs = append(segs, Seg{
			X0:    0,
			Y0:    blocks[0].entryY - 20,
			X1:    0,
			Y1:    blocks[0].entryY,
			Arrow: true,
		})
	}
	route(blocks, &segs)

	var nodes []Node
	var digits []Digit
	for _, b := range blocks {
		nodes = append(nodes, b.nodes...)
		segs = append(segs, b.segs...)
		digits = append(digits, b.digits...)
	}
	return placeCaption(chart, nodes, segs, digits)
}

func emptyScene(chart *Chart) *Scene {
	var hasTitle, hasFooter bool
	var title, footer string
	if chart != nil {
		hasTitle, title = caption(chart.HasTitle, chart.Title)
		hasFooter, footer = caption(chart.HasFooter, chart.Footer)
	}
	var titleW, footerW int64
	if hasTitle {
		titleW = phraseWidth(title, 14.0)
	}
	if hasFooter {
		footerW = phraseWidth(footer, 14.0)
	}
	w := max(max(titleW, footerW), 32) + pad*2
	h := pad * 2
	titleAt := draw.Point{X: w / 2, Y: 0}
	footerAt := draw.Point{X: w / 2, Y: 0}
	if hasTitle {
		titleAt.Y = pad + 16
		h += 28
	}
	if hasFooter {
		footerAt.Y = h + 16
		h += 28
	}
	h = max(h, 32)
	return &Scene{
		HasTitle:  hasTitle,
		Title:     title,
		HasFooter: hasFooter,
		Footer:    footer,
		TitleAt:   titleAt,
		FooterAt:  footerAt,
		Width:     w,
		Height:    h,
	}
}

func caption(has bool, text string) (bool, string) {
	if !has || text == "" {
		return false, ""
	}
	return true, text
}

func placeCaption(chart *Chart, nodes []Node, segs []Seg, digits []Digit) *Scene {
	hasTitle, title := caption(chart.HasTitle, chart.Title)
	hasFooter, footer := caption(chart.HasFooter, chart.Footer)
	x0, y0, x1, y1 := geometryBounds(nodes, segs, digits)
	contentW := max(x1-x0, 1)
	contentH := max(y1-y0, 1)
	var titleW, footerW int64
	if hasTitle {
		titleW = phraseWidth(title, 14.0)
	}
	if hasFooter {
		footerW = phraseWidth(footer, 14.0)
	}
	innerW := max(max(contentW, titleW), footerW)
	var titleH, footerH int64
	if hasTitle {
		titleH = 28
	}
	if hasFooter {
		footerH = 28
	}
	w := innerW + pad*2
	h := contentH + titleH + footerH + pad*2
	dx := pad + (innerW-contentW)/2 - x0
	dy := pad + titleH - y0
	translateNodes(nodes, dx, dy)
	translateSegs(segs, dx, dy)
	translateDigits(digits, dx, dy)
	titleAt := draw.Point{X: w / 2, Y: pad + 16}
	footerAt := draw.Point{X: w / 2, Y: h - pad - 6}
	paths := BuildPolylines(segs)
	dots := buildDots(paths)
	return &Scene{
		Nodes:     nodes,
		Segs:      segs,
		Paths:     paths,
		Dots:      dots,
		Digits:    digits,
		HasTitle:  hasTitle,
		Title:     title,
		HasFooter: hasFooter,
		Footer:    footer,
		TitleAt:   titleAt,
		FooterAt:  footerAt,
		Width:     w,
		Height:    h,
	}
}

// BuildPolylines joins touching segments into wires, ending a wire where an arrow lands.
func BuildPolylines(segs []Seg) []Polyline {
	paths := make([]Polyline, 0, len(segs)/2+1)
	for _, seg := range segs {
		from := draw.Point{X: seg.X0, Y: seg.Y0}
		to := draw.Point{X: seg.X1, Y: seg.Y1}
		if len(paths) > 0 {
			last := &paths[len(paths)-1]
			if !last.Arrow && last.Points[len(last.Points)-1] == from {
				last.Points = append(last.Points, to)
				if seg.Arrow {
					last.Arrow = true
				}
				continue
			}
		}
		paths = append(paths, Polyline{
			Points: []draw.Point{from, to},
			Arrow:  seg.Arrow,
		})
	}
	return paths
}

func buildDots(paths []Polyline) []draw.Point {
	type tipEntry struct {
		tip draw.Point
		idx int
	}
	var byTip []tipEntry
	for idx, p := range paths {
		if p.Arrow {
			byTip = append(byTip, tipEntry{
				tip: p.Points[len(p.Points)-1],
				idx: idx,
			})
		}
	}
	if len(byTip) == 0 {
		return nil
	}
	slices.SortFunc(byTip, func(a, b tipEntry) int {
		if a.tip.X != b.tip.X {
			return cmp.Compare(a.tip.X, b.tip.X)
		}
		if a.tip.Y != b.tip.Y {
			return cmp.Compare(a.tip.Y, b.tip.Y)
		}
		return cmp.Compare(a.idx, b.idx)
	})
	var dots []draw.Point
	i := 0
	for i < len(byTip) {
		tip := byTip[i].tip
		j := i + 1
		for j < len(byTip) && byTip[j].tip == tip {
			j++
		}
		group := make([][]draw.Point, j-i)
		for k := i; k < j; k++ {
			group[k-i] = paths[byTip[k].idx].Points
		}
		dots = append(dots, draw.Junctions(group)...)
		i = j
	}
	return dots
}

func layoutBlock(state State, names map[string]int) block {
	var lines []string
	lines = pushVisual(lines, state.Name)
	head := len(lines)
	for _, out := range state.Outputs {
		lines = pushVisual(lines, out.Text)
	}
	w, h := stateSize(lines, head)
	p := piece{
		nodes: []Node{{
			Kind:  KindState,
			X:     -w / 2,
			Y:     0,
			W:     w,
			H:     h,
			Lines: lines,
			Head:  head,
		}},
		attach: draw.Point{X: 0, Y: 0},
	}
	switch state.Exit.Kind {
	case ExitNone:
	case ExitLink:
		p.exits = append(p.exits, port{
			x:      0,
			y:      h,
			target: names[state.Exit.Link.Target],
			spine:  true,
		})
	case ExitDecision:
		child := layoutDecision(state.Exit.Decision, true, names)
		child.translate(0, h+gap)
		p.segs = connectSegs(p.segs, draw.Point{X: 0, Y: h}, draw.Point{X: 0, Y: h + gap})
		p.absorb(child)
	}
	return block{
		nodes:  p.nodes,
		segs:   p.segs,
		digits: p.digits,
		exits:  p.exits,
	}
}

func layoutDecision(decision *Decision, spine bool, names map[string]int) piece {
	lines := visual(decision.Condition)
	dw, dh := diamondSize(lines)
	p := piece{
		nodes: []Node{{
			Kind:  KindDiamond,
			X:     -dw / 2,
			Y:     0,
			W:     dw,
			H:     dh,
			Lines: lines,
		}},
		digits: []Digit{
			{Text: "0", X: -7, Y: dh + 13, End: true},
			{Text: "1", X: dw/2 + 5, Y: dh/2 - 7, End: false},
		},
	}
	zero := layoutBranch(decision.Zero, false, spine, names)
	zero.translate(0, dh)
	p.segs = connectSegs(p.segs, draw.Point{X: 0, Y: dh}, zero.attach)
	zeroRight := dw / 2
	if maxX, ok := nodeMaxX(zero.nodes); ok {
		zeroRight = maxX
	}
	p.absorb(zero)

	tip := draw.Point{X: dw / 2, Y: dh / 2}
	one := layoutBranch(decision.One, true, false, names)
	one.translate(tip.X, tip.Y)
	if left, ok := nodeMinX(one.nodes); ok {
		limit := max(zeroRight, dw/2)
		if g := limit + hGap - left; g > 0 {
			one.translate(g, 0)
		}
	}
	p.segs = connectSegs(p.segs, tip, one.attach)
	p.absorb(one)
	return p
}

func layoutBranch(branch Branch, right bool, spine bool, names map[string]int) piece {
	var p piece
	if branch.HasCond {
		lines := visual(branch.Cond)
		bw, bh := boxSize(lines)
		var x, y int64
		var attach, cont draw.Point
		if right {
			x = hGap
			y = -bh / 2
			attach = draw.Point{X: hGap, Y: 0}
			cont = draw.Point{X: hGap + bw/2, Y: bh / 2}
		} else {
			x = -bw / 2
			y = gap
			attach = draw.Point{X: 0, Y: gap}
			cont = draw.Point{X: 0, Y: gap + bh}
		}
		p.nodes = append(p.nodes, Node{
			Kind:  KindCond,
			X:     x,
			Y:     y,
			W:     bw,
			H:     bh,
			Lines: lines,
		})
		p.attach = attach
		attachNext(&p, cont, branch.Next, spine && !right, names)
		return p
	}
	switch branch.Next.Kind {
	case NextLink:
		p.attach = draw.Point{X: 0, Y: 0}
		p.exits = append(p.exits, port{
			x:      0,
			y:      0,
			target: names[branch.Next.Link.Target],
			spine:  spine,
		})
	case NextDecision:
		child := layoutDecision(branch.Next.Decision, spine && !right, names)
		if right {
			var minX int64
			if m, ok := nodeMinX(child.nodes); ok {
				minX = m
			}
			dx := hGap - minX
			child.translate(dx, gap)
			p.attach = draw.Point{X: dx, Y: gap}
		} else {
			child.translate(0, gap)
			p.attach = draw.Point{X: 0, Y: gap}
		}
		p.absorb(child)
	}
	return p
}

func attachNext(p *piece, cont draw.Point, next Next, spine bool, names map[string]int) {
	switch next.Kind {
	case NextLink:
		p.exits = append(p.exits, port{
			x:      cont.X,
			y:      cont.Y,
			target: names[next.Link.Target],
			spine:  spine,
		})
	case NextDecision:
		child := layoutDecision(next.Decision, spine, names)
		child.translate(cont.X, cont.Y+gap)
		p.segs = connectSegs(p.segs, cont, draw.Point{X: cont.X, Y: cont.Y + gap})
		p.absorb(child)
	}
}

type wire struct {
	forward  bool
	yLo      int64
	yHi      int64
	from     draw.Point
	next     bool
	hasVia   bool
	via      int64
	entry    draw.Point
	yClear   int64
	approach int64
	group    wireGroup
	lane     int
}

type wireGroup struct {
	src int
	dst int
}

func straight(exit port, index int) bool {
	return exit.spine && exit.x == 0 && exit.target == index+1
}

func route(blocks []block, segs *[]Seg) {
	var wires []wire
	for index := range blocks {
		b := &blocks[index]
		var leaving []port
		for _, exit := range b.exits {
			if straight(exit, index) {
				*segs = append(*segs, Seg{
					X0:    exit.x,
					Y0:    exit.y,
					X1:    0,
					Y1:    blocks[exit.target].entryY,
					Arrow: true,
				})
			} else {
				leaving = append(leaving, exit)
			}
		}
		type targetEntry struct {
			target int
			x      int64
		}
		var targets []targetEntry
		for _, exit := range leaving {
			found := false
			for i := range targets {
				if targets[i].target == exit.target {
					if exit.x > targets[i].x {
						targets[i].x = exit.x
					}
					found = true
					break
				}
			}
			if !found {
				targets = append(targets, targetEntry{target: exit.target, x: exit.x})
			}
		}
		slices.SortStableFunc(targets, func(a, b targetEntry) int {
			aFwd := a.target > index
			bFwd := b.target > index
			if aFwd != bFwd {
				if aFwd {
					return 1
				}
				return -1
			}
			if aFwd {
				return cmp.Compare(b.x, a.x)
			}
			return cmp.Compare(a.x, b.x)
		})
		lastColumn := int64(math.MinInt64)
		for row, te := range targets {
			target := te.target
			var group []port
			hasCol := false
			var maxCol int64
			for _, exit := range leaving {
				if exit.target == target {
					group = append(group, exit)
					if exit.x > 0 {
						c := dropColumn(b.nodes, exit)
						if !hasCol || c > maxCol {
							maxCol = c
							hasCol = true
						}
					}
				}
			}
			if hasCol {
				maxCol = max(maxCol, lastColumn+rowStep)
				lastColumn = maxCol
			}
			yClear := b.bottom + clear + int64(row)*rowStep
			app := blocks[target].entryY - approach
			for _, exit := range group {
				hasVia := hasCol && exit.x > 0 && clearRun(b.nodes, exit, maxCol)
				wires = append(wires, wire{
					forward:  target > index,
					next:     target == index+1,
					yLo:      min(yClear, app),
					yHi:      max(yClear, app),
					from:     draw.Point{X: exit.x, Y: exit.y},
					hasVia:   hasVia,
					via:      maxCol,
					entry:    draw.Point{X: 0, Y: blocks[target].entryY},
					yClear:   yClear,
					approach: app,
					group:    wireGroup{src: index, dst: target},
				})
			}
		}
	}
	assignLanes(wires, true)
	assignLanes(wires, false)
	minX, _, maxX, _ := blockBounds(blocks, *segs)
	for _, w := range wires {
		var channel int64
		if w.forward {
			channel = maxX + outset + int64(w.lane)*channelStep
		} else {
			channel = minX - outset - int64(w.lane)*channelStep
		}
		drop := w.from.X
		if w.hasVia {
			drop = w.via
		}
		if w.next {
			*segs = pushPolyline(*segs, []draw.Point{
				w.from,
				{X: drop, Y: w.from.Y},
				{X: drop, Y: w.approach},
				{X: w.entry.X, Y: w.approach},
				w.entry,
			})
			continue
		}
		*segs = pushPolyline(*segs, []draw.Point{
			w.from,
			{X: drop, Y: w.from.Y},
			{X: drop, Y: w.yClear},
			{X: channel, Y: w.yClear},
			{X: channel, Y: w.approach},
			{X: w.entry.X, Y: w.approach},
			w.entry,
		})
	}
}

func dropColumn(nodes []Node, exit port) int64 {
	acc := exit.x
	for _, node := range nodes {
		if node.Y+node.H > exit.y+1 && node.X+node.W > exit.x-4 {
			acc = max(acc, node.X+node.W)
		}
	}
	return acc + channelStep
}

func clearRun(nodes []Node, exit port, x int64) bool {
	for _, node := range nodes {
		if node.Y < exit.y && exit.y < node.Y+node.H && node.X > exit.x && node.X < x {
			return false
		}
	}
	return true
}

func assignLanes(wires []wire, forward bool) {
	var order []int
	for i := range wires {
		if wires[i].forward == forward && !wires[i].next {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(wires[a].yLo, wires[b].yLo)
	})
	var laneEnd []int64
	taken := make(map[wireGroup]int)
	for _, index := range order {
		if lane, ok := taken[wires[index].group]; ok {
			wires[index].lane = lane
			continue
		}
		start := wires[index].yLo
		end := wires[index].yHi
		chosen := -1
		for lane, last := range laneEnd {
			if last <= start {
				laneEnd[lane] = end
				chosen = lane
				break
			}
		}
		if chosen < 0 {
			chosen = len(laneEnd)
			laneEnd = append(laneEnd, end)
		}
		wires[index].lane = chosen
		taken[wires[index].group] = chosen
	}
}

func blockBounds(blocks []block, segs []Seg) (int64, int64, int64, int64) {
	x0 := int64(math.MaxInt64)
	y0 := int64(math.MaxInt64)
	x1 := int64(math.MinInt64)
	y1 := int64(math.MinInt64)
	point := func(x, y int64) {
		x0 = min(x0, x)
		y0 = min(y0, y)
		x1 = max(x1, x)
		y1 = max(y1, y)
	}
	for _, b := range blocks {
		for _, node := range b.nodes {
			point(node.X, node.Y)
			point(node.X+node.W, node.Y+node.H)
		}
		for _, d := range b.digits {
			point(d.X, d.Y)
		}
	}
	for _, seg := range segs {
		point(seg.X0, seg.Y0)
		point(seg.X1, seg.Y1)
	}
	if x0 == math.MaxInt64 {
		return 0, 0, 1, 1
	}
	return x0, y0, x1, y1
}

func pushPolyline(segs []Seg, points []draw.Point) []Seg {
	compact := make([]draw.Point, 0, len(points))
	for _, pt := range points {
		if len(compact) == 0 || compact[len(compact)-1] != pt {
			compact = append(compact, pt)
		}
	}
	for i := 0; i+1 < len(compact); i++ {
		last := i+1 == len(compact)-1
		segs = append(segs, Seg{
			X0:    compact[i].X,
			Y0:    compact[i].Y,
			X1:    compact[i+1].X,
			Y1:    compact[i+1].Y,
			Arrow: last,
		})
	}
	return segs
}

func connectSegs(segs []Seg, from, to draw.Point) []Seg {
	if from == to {
		return segs
	}
	if from.X == to.X || from.Y == to.Y {
		return append(segs, Seg{X0: from.X, Y0: from.Y, X1: to.X, Y1: to.Y})
	}
	mid := draw.Point{X: to.X, Y: from.Y}
	segs = append(segs, Seg{X0: from.X, Y0: from.Y, X1: mid.X, Y1: mid.Y})
	return append(segs, Seg{X0: mid.X, Y0: mid.Y, X1: to.X, Y1: to.Y})
}

func (p *piece) translate(dx, dy int64) {
	if dx == 0 && dy == 0 {
		return
	}
	p.attach.X += dx
	p.attach.Y += dy
	translateNodes(p.nodes, dx, dy)
	translateSegs(p.segs, dx, dy)
	translateDigits(p.digits, dx, dy)
	for i := range p.exits {
		p.exits[i].x += dx
		p.exits[i].y += dy
	}
}

func (p *piece) absorb(other piece) {
	p.nodes = append(p.nodes, other.nodes...)
	p.segs = append(p.segs, other.segs...)
	p.exits = append(p.exits, other.exits...)
	p.digits = append(p.digits, other.digits...)
}

func translateBlock(b *block, dx, dy int64) {
	translateNodes(b.nodes, dx, dy)
	translateSegs(b.segs, dx, dy)
	translateDigits(b.digits, dx, dy)
	for i := range b.exits {
		b.exits[i].x += dx
		b.exits[i].y += dy
	}
}

func translateNodes(nodes []Node, dx, dy int64) {
	for i := range nodes {
		nodes[i].X += dx
		nodes[i].Y += dy
	}
}

func translateSegs(segs []Seg, dx, dy int64) {
	for i := range segs {
		segs[i].X0 += dx
		segs[i].Y0 += dy
		segs[i].X1 += dx
		segs[i].Y1 += dy
	}
}

func translateDigits(digits []Digit, dx, dy int64) {
	for i := range digits {
		digits[i].X += dx
		digits[i].Y += dy
	}
}

func blockBottom(b *block) int64 {
	_, _, _, y1 := geometryBounds(b.nodes, b.segs, b.digits)
	var exitY int64
	for _, pt := range b.exits {
		exitY = max(exitY, pt.y)
	}
	return max(y1, exitY)
}

func geometryBounds(nodes []Node, segs []Seg, digits []Digit) (int64, int64, int64, int64) {
	x0 := int64(math.MaxInt64)
	y0 := int64(math.MaxInt64)
	x1 := int64(math.MinInt64)
	y1 := int64(math.MinInt64)
	point := func(x, y int64) {
		x0 = min(x0, x)
		y0 = min(y0, y)
		x1 = max(x1, x)
		y1 = max(y1, y)
	}
	for _, node := range nodes {
		point(node.X, node.Y)
		point(node.X+node.W, node.Y+node.H)
	}
	for _, seg := range segs {
		point(seg.X0, seg.Y0)
		point(seg.X1, seg.Y1)
	}
	const digitW = int64(10)
	for _, d := range digits {
		w := digitW
		if d.Text != "0" && d.Text != "1" {
			w = int64(math.Ceil(width.TextWidth(d.Text, 11.0))) + 2
		}
		x := d.X
		if d.End {
			x = d.X - w
		}
		point(x, d.Y-12)
		point(x+w, d.Y+4)
	}
	if x0 == math.MaxInt64 {
		return 0, 0, 1, 1
	}
	return x0, y0, x1, y1
}

func nodeMinX(nodes []Node) (int64, bool) {
	if len(nodes) == 0 {
		return 0, false
	}
	m := nodes[0].X
	for _, n := range nodes[1:] {
		m = min(m, n.X)
	}
	return m, true
}

func nodeMaxX(nodes []Node) (int64, bool) {
	if len(nodes) == 0 {
		return 0, false
	}
	m := nodes[0].X + nodes[0].W
	for _, n := range nodes[1:] {
		m = max(m, n.X+n.W)
	}
	return m, true
}

func stateSize(lines []string, head int) (int64, int64) {
	widest := 0.0
	for index, line := range lines {
		w := width.TextWidth(line, fontSize)
		if index < head {
			w *= 1.08
		}
		widest = max(widest, w)
	}
	w := max(draw.Snap(int64(math.Ceil(widest))+32), 64)
	name := Header + int64(max(head, 1)-1)*lineHeight
	body := int64(max(len(lines)-head, 0))
	h := name
	if body > 0 {
		h = name + max(draw.Snap(body*lineHeight+12), 28)
	}
	return w, h
}

func boxSize(lines []string) (int64, int64) {
	widest := 0.0
	for _, line := range lines {
		widest = max(widest, width.TextWidth(line, fontSize))
	}
	count := max(int64(len(lines)), 1)
	w := max(draw.Snap(int64(math.Ceil(widest))+32), 40)
	h := max(draw.Snap(count*lineHeight+12), 28)
	return w, h
}

func diamondSize(lines []string) (int64, int64) {
	widest := 0.0
	for _, line := range lines {
		widest = max(widest, width.TextWidth(line, fontSize))
	}
	count := max(int64(len(lines)), 1)
	w := max(draw.Snap(((int64(math.Ceil(widest))+28)*3)/2), 64)
	h := max(draw.Snap(count*lineHeight+32), 48)
	return w, h
}

func visual(txt string) []string {
	return strings.Split(txt, "\n")
}

func pushVisual(lines []string, txt string) []string {
	return append(lines, strings.Split(txt, "\n")...)
}

func phraseWidth(txt string, size float64) int64 {
	var m int64
	for _, line := range strings.Split(txt, "\n") {
		m = max(m, int64(math.Ceil(width.TextWidth(line, size))))
	}
	return m
}
