package hls

import (
	"slices"
	"sort"
	"strconv"

	"github.com/eaSyMaxSU/TheGreatWave/internal/draw"
)

const (
	// gutter is the left column holding cycle badges.
	gutter int64 = 48
	// padTop is the spacing from a clock edge to the top of cards in that cycle.
	padTop int64 = 18
	// BoxH is the height of a single-cycle operator card.
	BoxH int64 = 40
	// trackSpacing is the spacing of parallel horizontal tracks and vertical lanes.
	trackSpacing int64 = 8
	// tagZone reserves space for an arrow and pill under an unread result.
	tagZone  int64 = 34
	minBand  int64 = 84
	usageGap int64 = 24
	// CellH is the height of a resource-usage pill.
	CellH   int64   = 20
	cellGap int64   = 4
	labelPt float64 = 12.0
	cellPt  float64 = 11.0

	// Badge, ExprX, Space, Arrow describe operator card interior layout.
	Badge int64 = 11
	ExprX int64 = 36
	Space int64 = 6
	Arrow int64 = 13
)

// Scene holds the laid-out geometry for an HLS schedule.
type Scene struct {
	Width     int64
	Height    int64
	Title     string
	HasTitle  bool
	TitleAt   draw.Point
	Footer    string
	HasFooter bool
	FooterAt  draw.Point
	Bands     []Band
	UsageX    int64
	CellW     int64
	Units     []Unit
	Wires     []Wire
	Dots      []Mark
	Registers []Mark
	Tags      []Tag
}

// Band is one clock-cycle row in the schedule.
type Band struct {
	Y      int64
	H      int64
	Cycle  uint32
	Counts [3]uint32
	Row    int64
}

// Unit is a rendered operator card, spanning one or more cycle bands.
type Unit struct {
	X       int64
	Y       int64
	W       int64
	H       int64
	Kind    Kind
	Expr    string
	ExprW   int64
	Result  string
	Latency uint32
	Stages  []int64
}

// Wire is a routed dependency edge from a producer card to a consumer input port.
type Wire struct {
	Points []draw.Point
	Kind   Kind
	Tip    draw.Point
}

// Mark is a junction dot or clock-edge register marker.
type Mark struct {
	X    int64
	Y    int64
	Kind Kind
}

// Tag is an output pill below a result that no later operator reads.
type Tag struct {
	X    int64
	Y    int64
	W    int64
	Text string
	Kind Kind
}

type column struct {
	free uint32
	w    int64
	x    int64
}

type link struct {
	from  int
	to    int
	right bool
	end   uint32
	gap   int
	lane  int
	long  bool
}

type cycleSpan struct {
	start uint32
	end   uint32
}

type netTrack struct {
	net int
	y   int64
}

// Symbol returns the Unicode display glyph for an operator kind.
func Symbol(kind Kind) string {
	switch kind {
	case KindAdd:
		return "+"
	case KindSub:
		return "\u2212"
	case KindMul:
		return "\u00d7"
	case KindDiv:
		return "\u00f7"
	default:
		return "?"
	}
}

// ComputeLayout computes integer-grid coordinates for all bands, cards, wires,
// registers, junction dots, and output tags in schedule.
func ComputeLayout(s *Schedule) *Scene {
	var head int64
	if s.HasTitle {
		head = 36
	}
	var foot int64
	if s.HasFooter {
		foot = 30
	}
	cycles := int(s.CycleCount)
	ops := s.Ops

	type measuredExpr struct {
		text string
		w    int64
	}
	exprs := make([]measuredExpr, len(ops))
	for i := range ops {
		text := expression(&ops[i])
		exprs[i] = measuredExpr{
			text: text,
			w:    draw.Measure(text, labelPt, false),
		}
	}

	cols, colOf := placeColumns(ops, func(i int) int64 { return exprs[i].w })
	links := buildLinks(ops)
	used := make([]bool, len(ops))
	for _, lk := range links {
		used[lk.from] = true
	}

	// Lanes: a value that skips a cycle drops through the gap beside its reader.
	gaps := len(cols) + 1
	gapLanes := make([][][]cycleSpan, gaps)
	var order []int
	for i, lk := range links {
		if lk.long {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		la, lb := links[a], links[b]
		if la.end != lb.end {
			if la.end < lb.end {
				return -1
			}
			return 1
		}
		ca, cb := ops[la.to].Cycle, ops[lb.to].Cycle
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
		return 0
	})
	for _, index := range order {
		lk := links[index]
		fromCol, toCol := colOf[lk.from], colOf[lk.to]
		var gap int
		if fromCol < toCol || (fromCol == toCol && !lk.right) {
			gap = toCol
		} else {
			gap = toCol + 1
		}
		sp := cycleSpan{start: lk.end, end: ops[lk.to].Cycle - 1}
		lane := firstFree(&gapLanes[gap], sp)
		links[index].gap = gap
		links[index].lane = lane
	}
	laneCount := make([]int64, gaps)
	for g := 0; g < gaps; g++ {
		laneCount[g] = int64(len(gapLanes[g]))
	}

	// Tracks: one per producer in each routing zone it crosses.
	zoneNets := make([][]int, cycles)
	zoneTag := make([]bool, cycles)
	for _, lk := range links {
		pushOnce(&zoneNets[lk.end], lk.from)
		if lk.long {
			pushOnce(&zoneNets[ops[lk.to].Cycle-1], lk.from)
		}
	}
	for index := range ops {
		if !used[index] {
			zoneTag[ops[index].Cycle+ops[index].Latency-1] = true
		}
	}

	// Precompute operator counts per cycle in one linear pass.
	cycleCounts := make([][3]uint32, cycles)
	for i := range ops {
		op := &ops[i]
		ki := kindIndex(op.Kind)
		start := int(op.Cycle)
		end := int(min(op.Cycle+op.Latency, s.CycleCount))
		for c := start; c < end; c++ {
			cycleCounts[c][ki]++
		}
	}

	// Bands.
	bands := make([]Band, 0, cycles)
	y := head
	trackY := make([][]netTrack, cycles)
	for cycle := 0; cycle < cycles; cycle++ {
		tracks := int64(len(zoneNets[cycle]))
		var tag int64
		if zoneTag[cycle] {
			tag = tagZone
		}
		zone := tag
		if tracks > 0 {
			zone += 12 + (tracks-1)*trackSpacing + 14
		}
		h := max(padTop+BoxH+zone+10, minBand)
		start := y + padTop + BoxH + tag
		room := y + h - start
		first := start + (room-max(tracks-1, 0)*trackSpacing)/2
		if len(zoneNets[cycle]) > 0 {
			trackY[cycle] = make([]netTrack, len(zoneNets[cycle]))
			for k, net := range zoneNets[cycle] {
				trackY[cycle][k] = netTrack{net: net, y: first + int64(k)*trackSpacing}
			}
		}
		bands = append(bands, Band{
			Y:      y,
			H:      h,
			Cycle:  uint32(cycle),
			Counts: cycleCounts[cycle],
			Row:    y + padTop + BoxH/2,
		})
		y += h
	}
	bodyEnd := y

	// Columns and gaps.
	gapX := make([]int64, gaps)
	gapW := make([]int64, gaps)
	x := gutter
	for gap := 0; gap < gaps; gap++ {
		lanes := laneCount[gap]
		var w int64
		switch {
		case lanes > 0:
			w = 16 + (lanes-1)*trackSpacing + 16
		case gap == 0 || gap == gaps-1:
			w = 8
		default:
			w = 28
		}
		gapX[gap] = x
		gapW[gap] = w
		x += w
		if gap < len(cols) {
			cols[gap].x = x
			x += cols[gap].w
		}
	}
	laneX := func(gap, lane int) int64 {
		lanes := laneCount[gap]
		return gapX[gap] + (gapW[gap]-(lanes-1)*trackSpacing)/2 + int64(lane)*trackSpacing
	}

	// Usage cells: all decimal digits share the same advance, so max count sets cellW.
	var maxCount uint32
	hasBands := len(bands) > 0
	for _, band := range bands {
		for _, c := range band.Counts {
			if c > maxCount {
				maxCount = c
			}
		}
	}
	var cellW int64 = 30
	if hasBands {
		countStr := strconv.FormatUint(uint64(maxCount), 10)
		cellW = max(draw.Measure(countStr, cellPt, true)+draw.Measure("\u00f7", cellPt, true)+14, 30)
	}
	usageX := x + usageGap
	width := usageX + 3*cellW + 2*cellGap + 8
	if cycles == 0 {
		width = gutter + 48
	}
	if s.HasTitle {
		width = max(width, draw.Measure(s.Title, 15.0, true)+16)
	}
	if s.HasFooter {
		width = max(width, draw.Measure(s.Footer, 12.0, false)+16)
	}
	width = max(width, 64)

	// Cards.
	units := make([]Unit, len(ops))
	for index := range ops {
		op := &ops[index]
		col := cols[colOf[index]]
		first := bands[op.Cycle]
		last := bands[op.Cycle+op.Latency-1]
		top := first.Y + padTop
		var stages []int64
		if op.Latency > 1 {
			stages = make([]int64, 0, op.Latency-1)
			for c := op.Cycle + 1; c < op.Cycle+op.Latency; c++ {
				stages = append(stages, bands[c].Y)
			}
		}
		units[index] = Unit{
			X:       col.x,
			Y:       top,
			W:       col.w,
			H:       last.Y + padTop + BoxH - top,
			Kind:    op.Kind,
			Expr:    exprs[index].text,
			ExprW:   exprs[index].w,
			Result:  op.Result,
			Latency: op.Latency,
			Stages:  stages,
		}
	}

	// Wires.
	wires := make([]Wire, 0, len(links))
	netWires := make([][]int, len(ops))
	for _, lk := range links {
		from := &units[lk.from]
		to := &units[lk.to]
		exit := draw.Point{X: from.X + from.W/2, Y: from.Y + from.H - 2}
		var portX int64
		if lk.right {
			portX = to.X + (to.W*2)/3
		} else {
			portX = to.X + to.W/3
		}
		outTrack := findTrack(trackY[lk.end], lk.from)
		capPts := 4
		if lk.long {
			capPts = 6
		}
		points := make([]draw.Point, 0, capPts)
		points = append(points, exit, draw.Point{X: exit.X, Y: outTrack})
		if lk.long {
			lx := laneX(lk.gap, lk.lane)
			inTrack := findTrack(trackY[ops[lk.to].Cycle-1], lk.from)
			points = append(points,
				draw.Point{X: lx, Y: outTrack},
				draw.Point{X: lx, Y: inTrack},
				draw.Point{X: portX, Y: inTrack},
			)
		} else {
			points = append(points, draw.Point{X: portX, Y: outTrack})
		}
		points = append(points, draw.Point{X: portX, Y: to.Y - 6})
		wireIdx := len(wires)
		netWires[lk.from] = append(netWires[lk.from], wireIdx)
		wires = append(wires, Wire{
			Points: points,
			Kind:   from.Kind,
			Tip:    draw.Point{X: portX, Y: to.Y},
		})
	}

	// Branch dots, and a register wherever a value crosses a clock edge.
	var dots []Mark
	var registers []Mark
	seenRegs := make(map[draw.Point]struct{})
	var innerBands []Band
	if len(bands) > 1 {
		innerBands = bands[1:]
	}
	for net, wireIndices := range netWires {
		if len(wireIndices) == 0 {
			continue
		}
		kind := units[net].Kind
		paths := make([][]draw.Point, len(wireIndices))
		for i, wi := range wireIndices {
			paths[i] = wires[wi].Points
		}
		for _, pt := range draw.Junctions(paths) {
			dots = append(dots, Mark{X: pt.X, Y: pt.Y, Kind: kind})
		}
		for _, wi := range wireIndices {
			pts := wires[wi].Points
			for k := 0; k+1 < len(pts); k++ {
				a, b := pts[k], pts[k+1]
				if a.X != b.X {
					continue
				}
				y0, y1 := min(a.Y, b.Y), max(a.Y, b.Y)
				startIdx := sort.Search(len(innerBands), func(idx int) bool {
					return innerBands[idx].Y > y0
				})
				for _, band := range innerBands[startIdx:] {
					if band.Y >= y1 {
						break
					}
					pt := draw.Point{X: a.X, Y: band.Y}
					if _, exists := seenRegs[pt]; !exists {
						seenRegs[pt] = struct{}{}
						registers = append(registers, Mark{X: a.X, Y: band.Y, Kind: kind})
					}
				}
			}
		}
	}

	// A result that nothing reads leaves through a pill under its card.
	var tags []Tag
	for index := range units {
		if !used[index] {
			u := &units[index]
			tags = append(tags, Tag{
				X:    u.X + u.W/2,
				Y:    u.Y + u.H,
				W:    max(draw.Snap(draw.Measure(u.Result, cellPt, true)+16), 28),
				Text: u.Result,
				Kind: u.Kind,
			})
		}
	}

	height := max(bodyEnd+foot, 32)
	return &Scene{
		Width:     width,
		Height:    height,
		Title:     s.Title,
		HasTitle:  s.HasTitle,
		TitleAt:   draw.Point{X: width / 2, Y: 20},
		Footer:    s.Footer,
		HasFooter: s.HasFooter,
		FooterAt:  draw.Point{X: width / 2, Y: bodyEnd + 20},
		Bands:     bands,
		UsageX:    usageX,
		CellW:     cellW,
		Units:     units,
		Wires:     wires,
		Dots:      dots,
		Registers: registers,
		Tags:      tags,
	}
}

func findTrack(tracks []netTrack, net int) int64 {
	for _, t := range tracks {
		if t.net == net {
			return t.y
		}
	}
	panic("hls: net track missing")
}

func firstFree(lanes *[][]cycleSpan, sp cycleSpan) int {
	for lane, spans := range *lanes {
		overlap := false
		for _, existing := range spans {
			if existing.start <= sp.end && sp.start <= existing.end {
				overlap = true
				break
			}
		}
		if !overlap {
			(*lanes)[lane] = append((*lanes)[lane], sp)
			return lane
		}
	}
	*lanes = append(*lanes, []cycleSpan{sp})
	return len(*lanes) - 1
}

func pushOnce(list *[]int, value int) {
	for _, v := range *list {
		if v == value {
			return
		}
	}
	*list = append(*list, value)
}

func buildLinks(ops []Op) []link {
	defined := make(map[string]int, len(ops))
	var links []link
	for index := range ops {
		op := &ops[index]
		operands := [2]struct {
			right bool
			op    Operand
		}{
			{false, op.Left},
			{true, op.Right},
		}
		for _, item := range operands {
			name, ok := OperandName(item.op)
			if !ok {
				continue
			}
			if from, exists := defined[name]; exists {
				producer := &ops[from]
				end := producer.Cycle + producer.Latency - 1
				links = append(links, link{
					from:  from,
					to:    index,
					right: item.right,
					end:   end,
					long:  op.Cycle > end+1,
				})
			}
		}
		defined[op.Result] = index
	}
	return links
}

func kindIndex(kind Kind) int {
	switch kind {
	case KindAdd, KindSub:
		return 0
	case KindMul:
		return 1
	case KindDiv:
		return 2
	default:
		return 0
	}
}

func placeColumns(ops []Op, exprWidth func(int) int64) ([]column, []int) {
	var cols []column
	colOf := make([]int, len(ops))
	for i := range ops {
		op := &ops[i]
		w := cardWidthMeasured(exprWidth(i), op.Result, op.Latency)
		slot := -1
		for idx, c := range cols {
			if c.free <= op.Cycle {
				slot = idx
				break
			}
		}
		if slot >= 0 {
			cols[slot].free = op.Cycle + op.Latency
			cols[slot].w = max(cols[slot].w, w)
			colOf[i] = slot
		} else {
			cols = append(cols, column{
				free: op.Cycle + op.Latency,
				w:    w,
			})
			colOf[i] = len(cols) - 1
		}
	}
	return cols, colOf
}

func expression(op *Op) string {
	return formatOperand(op.Left) + " " + Symbol(op.Kind) + " " + formatOperand(op.Right)
}

func formatOperand(op Operand) string {
	if op.IsConst {
		return strconv.FormatInt(op.Const, 10)
	}
	return op.Name
}

func cardWidthMeasured(exprW int64, result string, latency uint32) int64 {
	body := ExprX + exprW + Space + Arrow + draw.Measure(result, labelPt, true) + 14
	var busy int64
	if latency > 1 {
		busyText := strconv.FormatUint(uint64(latency), 10) + " cycles"
		busy = draw.Measure(busyText, 10.0, false) + 24
	}
	return max(draw.Snap(max(body, busy)), 84)
}
