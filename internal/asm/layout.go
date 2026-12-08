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
	totalLines := 0
	for i := range chart.States {
		totalLines += 1 + len(chart.States[i].Outputs) + 4
	}
	lineSlab := make([]string, 0, totalLines)
	for i := range chart.States {
		blocks[i], lineSlab = layoutBlock(&chart.States[i], names, lineSlab)
	}

	y := int64(24)
	totalNodes := 0
	totalBlockSegs := 0
	totalDigits := 0
	totalExits := 0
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
		totalNodes += len(b.nodes)
		totalBlockSegs += len(b.segs)
		totalDigits += len(b.digits)
		totalExits += len(b.exits)
	}

	segs := make([]Seg, 0, 1+totalExits*6+totalBlockSegs)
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

	nodes := make([]Node, 0, totalNodes)
	digits := make([]Digit, 0, totalDigits)
	for i := range blocks {
		b := &blocks[i]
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
	if len(segs) == 0 {
		return nil
	}
	paths := make([]Polyline, 0, len(segs)/2+1)
	ptsSlab := make([]draw.Point, 0, len(segs)*2)
	for _, seg := range segs {
		from := draw.Point{X: seg.X0, Y: seg.Y0}
		to := draw.Point{X: seg.X1, Y: seg.Y1}
		if len(paths) > 0 {
			last := &paths[len(paths)-1]
			if !last.Arrow && last.Points[len(last.Points)-1] == from {
				ptsSlab = append(ptsSlab, to)
				last.Points = ptsSlab[len(ptsSlab)-len(last.Points)-1 : len(ptsSlab) : len(ptsSlab)]
				if seg.Arrow {
					last.Arrow = true
				}
				continue
			}
		}
		start := len(ptsSlab)
		ptsSlab = append(ptsSlab, from, to)
		paths = append(paths, Polyline{
			Points: ptsSlab[start : start+2 : start+2],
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
	byTip := make([]tipEntry, 0, len(paths))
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
	var group [][]draw.Point
	i := 0
	for i < len(byTip) {
		tip := byTip[i].tip
		j := i + 1
		for j < len(byTip) && byTip[j].tip == tip {
			j++
		}
		if j-i >= 2 {
			group = group[:0]
			for k := i; k < j; k++ {
				group = append(group, paths[byTip[k].idx].Points)
			}
			dots = append(dots, draw.Junctions(group)...)
		}
		i = j
	}
	return dots
}

func layoutBlock(state *State, names map[string]int, lineSlab []string) (block, []string) {
	lineStart := len(lineSlab)
	lineSlab = appendVisual(lineSlab, state.Name)
	head := len(lineSlab) - lineStart
	for _, out := range state.Outputs {
		lineSlab = appendVisual(lineSlab, out.Text)
	}
	lines := lineSlab[lineStart:len(lineSlab):len(lineSlab)]
	w, h := stateSize(lines, head)
	b := block{
		nodes: make([]Node, 1, 4),
	}
	b.nodes[0] = Node{
		Kind:  KindState,
		X:     -w / 2,
		Y:     0,
		W:     w,
		H:     h,
		Lines: lines,
		Head:  head,
	}
	switch state.Exit.Kind {
	case ExitNone:
	case ExitLink:
		b.exits = append(b.exits, port{
			x:      0,
			y:      h,
			target: names[state.Exit.Link.Target],
			spine:  true,
		})
	case ExitDecision:
		b.segs = connectSegs(b.segs, draw.Point{X: 0, Y: h}, draw.Point{X: 0, Y: h + gap})
		nodeStart, segStart, exitStart, digitStart := len(b.nodes), len(b.segs), len(b.exits), len(b.digits)
		lineSlab = layoutDecisionInto(&b, state.Exit.Decision, true, names, lineSlab)
		translateSlice(&b, nodeStart, segStart, exitStart, digitStart, 0, h+gap)
	}
	return b, lineSlab
}

func layoutDecisionInto(b *block, decision *Decision, spine bool, names map[string]int, lineSlab []string) []string {
	lineStart := len(lineSlab)
	lineSlab = appendVisual(lineSlab, decision.Condition)
	lines := lineSlab[lineStart:len(lineSlab):len(lineSlab)]
	dw, dh := diamondSize(lines)
	b.nodes = append(b.nodes, Node{
		Kind:  KindDiamond,
		X:     -dw / 2,
		Y:     0,
		W:     dw,
		H:     dh,
		Lines: lines,
	})
	b.digits = append(b.digits,
		Digit{Text: "0", X: -7, Y: dh + 13, End: true},
		Digit{Text: "1", X: dw/2 + 5, Y: dh/2 - 7, End: false},
	)

	zNodeStart, zSegStart, zExitStart, zDigitStart := len(b.nodes), len(b.segs), len(b.exits), len(b.digits)
	var zAttach draw.Point
	zAttach, lineSlab = layoutBranchInto(b, decision.Zero, false, spine, names, lineSlab)
	translateSlice(b, zNodeStart, zSegStart, zExitStart, zDigitStart, 0, dh)
	zAttach.Y += dh
	b.segs = insertConnectSegs(b.segs, zSegStart, draw.Point{X: 0, Y: dh}, zAttach)
	zeroRight := dw / 2
	if maxX, ok := nodeMaxX(b.nodes[zNodeStart:]); ok {
		zeroRight = maxX
	}

	tip := draw.Point{X: dw / 2, Y: dh / 2}
	oNodeStart, oSegStart, oExitStart, oDigitStart := len(b.nodes), len(b.segs), len(b.exits), len(b.digits)
	var oAttach draw.Point
	oAttach, lineSlab = layoutBranchInto(b, decision.One, true, false, names, lineSlab)
	dx, dy := tip.X, tip.Y
	if left, ok := nodeMinX(b.nodes[oNodeStart:]); ok {
		limit := max(zeroRight, dw/2)
		if g := limit + hGap - (left + dx); g > 0 {
			dx += g
		}
	}
	translateSlice(b, oNodeStart, oSegStart, oExitStart, oDigitStart, dx, dy)
	oAttach.X += dx
	oAttach.Y += dy
	b.segs = insertConnectSegs(b.segs, oSegStart, tip, oAttach)
	return lineSlab
}

func layoutBranchInto(b *block, branch Branch, right bool, spine bool, names map[string]int, lineSlab []string) (draw.Point, []string) {
	if branch.HasCond {
		lineStart := len(lineSlab)
		lineSlab = appendVisual(lineSlab, branch.Cond)
		lines := lineSlab[lineStart:len(lineSlab):len(lineSlab)]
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
		b.nodes = append(b.nodes, Node{
			Kind:  KindCond,
			X:     x,
			Y:     y,
			W:     bw,
			H:     bh,
			Lines: lines,
		})
		lineSlab = attachNextInto(b, cont, branch.Next, spine && !right, names, lineSlab)
		return attach, lineSlab
	}
	switch branch.Next.Kind {
	case NextLink:
		b.exits = append(b.exits, port{
			x:      0,
			y:      0,
			target: names[branch.Next.Link.Target],
			spine:  spine,
		})
		return draw.Point{X: 0, Y: 0}, lineSlab
	case NextDecision:
		nodeStart, segStart, exitStart, digitStart := len(b.nodes), len(b.segs), len(b.exits), len(b.digits)
		lineSlab = layoutDecisionInto(b, branch.Next.Decision, spine && !right, names, lineSlab)
		if right {
			var minX int64
			if m, ok := nodeMinX(b.nodes[nodeStart:]); ok {
				minX = m
			}
			dx := hGap - minX
			translateSlice(b, nodeStart, segStart, exitStart, digitStart, dx, gap)
			return draw.Point{X: dx, Y: gap}, lineSlab
		}
		translateSlice(b, nodeStart, segStart, exitStart, digitStart, 0, gap)
		return draw.Point{X: 0, Y: gap}, lineSlab
	}
	return draw.Point{}, lineSlab
}

func attachNextInto(b *block, cont draw.Point, next Next, spine bool, names map[string]int, lineSlab []string) []string {
	switch next.Kind {
	case NextLink:
		b.exits = append(b.exits, port{
			x:      cont.X,
			y:      cont.Y,
			target: names[next.Link.Target],
			spine:  spine,
		})
	case NextDecision:
		b.segs = connectSegs(b.segs, cont, draw.Point{X: cont.X, Y: cont.Y + gap})
		nodeStart, segStart, exitStart, digitStart := len(b.nodes), len(b.segs), len(b.exits), len(b.digits)
		lineSlab = layoutDecisionInto(b, next.Decision, spine, names, lineSlab)
		translateSlice(b, nodeStart, segStart, exitStart, digitStart, cont.X, cont.Y+gap)
	}
	return lineSlab
}

func translateSlice(b *block, nodeStart, segStart, exitStart, digitStart int, dx, dy int64) {
	if dx == 0 && dy == 0 {
		return
	}
	translateNodes(b.nodes[nodeStart:], dx, dy)
	translateSegs(b.segs[segStart:], dx, dy)
	translateDigits(b.digits[digitStart:], dx, dy)
	for i := exitStart; i < len(b.exits); i++ {
		b.exits[i].x += dx
		b.exits[i].y += dy
	}
}

func insertConnectSegs(segs []Seg, pos int, from, to draw.Point) []Seg {
	if from == to {
		return segs
	}
	if from.X == to.X || from.Y == to.Y {
		seg := Seg{X0: from.X, Y0: from.Y, X1: to.X, Y1: to.Y}
		segs = append(segs, Seg{})
		copy(segs[pos+1:], segs[pos:])
		segs[pos] = seg
		return segs
	}
	mid := draw.Point{X: to.X, Y: from.Y}
	segs = append(segs, Seg{}, Seg{})
	copy(segs[pos+2:], segs[pos:])
	segs[pos] = Seg{X0: from.X, Y0: from.Y, X1: mid.X, Y1: mid.Y}
	segs[pos+1] = Seg{X0: mid.X, Y0: mid.Y, X1: to.X, Y1: to.Y}
	return segs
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
	type targetEntry struct {
		target int
		x      int64
	}
	var wires []wire
	var leaving []port
	var targets []targetEntry
	var group []port
	for index := range blocks {
		b := &blocks[index]
		leaving = leaving[:0]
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
		targets = targets[:0]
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
			group = group[:0]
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
	if len(wires) == 0 {
		return
	}
	var orderBuf []int
	var laneEndBuf []int64
	// Forward (dst > src) and backward (dst <= src) wire groups are disjoint.
	takenBuf := make(map[wireGroup]int, len(wires))
	orderBuf, laneEndBuf = assignLanes(wires, true, orderBuf, laneEndBuf, takenBuf)
	assignLanes(wires, false, orderBuf, laneEndBuf, takenBuf)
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
			pts := [5]draw.Point{
				w.from,
				{X: drop, Y: w.from.Y},
				{X: drop, Y: w.approach},
				{X: w.entry.X, Y: w.approach},
				w.entry,
			}
			*segs = pushPolyline(*segs, pts[:])
			continue
		}
		pts := [7]draw.Point{
			w.from,
			{X: drop, Y: w.from.Y},
			{X: drop, Y: w.yClear},
			{X: channel, Y: w.yClear},
			{X: channel, Y: w.approach},
			{X: w.entry.X, Y: w.approach},
			w.entry,
		}
		*segs = pushPolyline(*segs, pts[:])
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

func assignLanes(wires []wire, forward bool, order []int, laneEnd []int64, taken map[wireGroup]int) ([]int, []int64) {
	order = order[:0]
	for i := range wires {
		if wires[i].forward == forward && !wires[i].next {
			order = append(order, i)
		}
	}
	if len(order) == 0 {
		return order, laneEnd
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(wires[a].yLo, wires[b].yLo)
	})
	laneEnd = laneEnd[:0]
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
	return order, laneEnd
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
	var compactArr [8]draw.Point
	compact := compactArr[:0]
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

func appendVisual(lines []string, txt string) []string {
	for {
		idx := strings.IndexByte(txt, '\n')
		if idx < 0 {
			return append(lines, txt)
		}
		lines = append(lines, txt[:idx])
		txt = txt[idx+1:]
	}
}

func phraseWidth(txt string, size float64) int64 {
	var m int64
	for {
		idx := strings.IndexByte(txt, '\n')
		var line string
		if idx < 0 {
			line = txt
		} else {
			line = txt[:idx]
		}
		m = max(m, int64(math.Ceil(width.TextWidth(line, size))))
		if idx < 0 {
			return m
		}
		txt = txt[idx+1:]
	}
}
