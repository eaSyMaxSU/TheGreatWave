package gtl

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strconv"

	"github.com/eaSyMaxSU/TheGreatWave/internal/draw"
)

const (
	labelFont    = 11.0
	netFont      = 10.0
	trackStep    = int64(8)
	stubLen      = int64(12)
	rowGap       = int64(28)
	pillHeight   = int64(18)
	bubbleRadius = int64(4)
	selectDrop   = int64(16)
)

// Role identifies the pin pill styling category.
type Role uint8

const (
	RoleInput Role = iota
	RoleConst
	RoleOutput
)

// Symbol describes a placed gate symbol in the laid-out scene.
type Symbol struct {
	X     int64
	Y     int64
	W     int64
	H     int64
	Kind  Kind
	Label string
	Data  []int64
}

// Pill describes a placed input, tie-off constant, or live-output pin pill.
type Pill struct {
	X    int64
	Y    int64
	W    int64
	Text string
	Role Role
}

// NetLabel describes a placed internal net name label.
type NetLabel struct {
	X    int64
	Y    int64
	Text string
}

// Scene holds the complete integer-grid geometry for a laid-out gate netlist.
type Scene struct {
	Width     int64
	Height    int64
	HasTitle  bool
	Title     string
	TitleAt   draw.Point
	HasFooter bool
	Footer    string
	FooterAt  draw.Point
	Gates     []Symbol
	Wires     [][]draw.Point
	Dots      []draw.Point
	Pills     []Pill
	Nets      []NetLabel
}

type pinName struct {
	text  string
	role  Role
	valid bool
}

type draft struct {
	w        int64
	h        int64
	stack    int64
	inOff    [maxPorts]int64
	inLen    int
	outOff   int64
	names    [maxPorts]pinName
	namesLen int
	result   string
	live     bool
}

type pathKind uint8

const (
	pathNext pathKind = iota
	pathThrough
	pathDetour
)

type routedLink struct {
	from     int
	to       int
	port     int
	path     pathKind
	corridor int64
	up       int
	down     int
}

type rawLink struct {
	from int
	to   int
	port int
}

type feedEdge struct {
	from int
	port int
}

type keyedGate struct {
	key   int64
	index int
}

type takenSegment struct {
	other int64
	a     int
	b     int
	net   int
}

type overlapEntry struct {
	other int64
	net   int
}

type interval struct {
	lo int64
	hi int64
}

type trackKey struct {
	id   int
	isUp bool
}

type gapTrackEvent struct {
	row   int64
	track int
	net   int
}

func body(kind Kind) (int64, int64) {
	switch kind {
	case KindNot:
		return 40, 32
	case KindMux:
		return 44, 60
	case KindOr, KindNor, KindXor, KindXnor:
		return 60, 40
	default:
		return 56, 40
	}
}

func fillEntryOffsets(dst *[maxPorts]int64, kind Kind, h int64, n int) int {
	limit := min(max(n, 1), maxPorts)
	if kind == KindMux {
		rows := [3]int64{h + selectDrop, h * 3 / 10, h - h*3/10}
		if limit > len(rows) {
			limit = len(rows)
		}
		copy(dst[:limit], rows[:limit])
		return limit
	}
	m := int64(limit)
	for i := int64(1); i <= m; i++ {
		dst[i-1] = (2*i - 1) * h / (2 * m)
	}
	return limit
}

func exitDX(kind Kind, w int64) int64 {
	if kind.Invert() {
		return w + 2*bubbleRadius
	}
	return w
}

func appendTail(dst []draw.Point, kind Kind, x, y, w, h int64, port int, entry int64) []draw.Point {
	if kind == KindMux && port == 0 {
		mid := x + w/2
		return append(dst, draw.Point{X: mid, Y: entry}, draw.Point{X: mid, Y: y + h - 8})
	}
	var depth int64 = 4
	if kind == KindOr || kind == KindNor || kind == KindXor || kind == KindXnor {
		depth = 12
	}
	return append(dst, draw.Point{X: x + depth, Y: entry})
}

// ComputeLayout computes deterministic integer-grid geometry for net.
func ComputeLayout(net *Netlist) *Scene {
	if net == nil {
		net = &Netlist{}
	}
	var head int64
	if net.HasTitle {
		head = 36
	}
	var foot int64
	if net.HasFooter {
		foot = 30
	}
	writers := buildWriters(net)
	drafts := buildDrafts(net, writers)
	column := func(index int) int {
		return int(net.Gates[index].Column)
	}
	maxCol := 0
	for i := range drafts {
		if c := column(i); c > maxCol {
			maxCol = c
		}
	}
	rawLinks := buildLinks(net, writers)

	// Vertical placement, column by column.
	top := make([]int64, len(drafts))
	colCounts := make([]int, maxCol+1)
	for i := range drafts {
		colCounts[column(i)]++
	}
	colSlab := make([]int, len(drafts))
	cols := make([][]int, maxCol+1)
	off := 0
	for c, cnt := range colCounts {
		cols[c] = colSlab[off : off : off+cnt]
		off += cnt
	}
	for i := range drafts {
		c := column(i)
		cols[c] = append(cols[c], i)
	}

	feedCounts := make([]int, len(drafts))
	for _, l := range rawLinks {
		feedCounts[l.to]++
	}
	feedSlab := make([]feedEdge, len(rawLinks))
	feeds := make([][]feedEdge, len(drafts))
	off = 0
	for g, cnt := range feedCounts {
		feeds[g] = feedSlab[off : off : off+cnt]
		off += cnt
	}
	for _, l := range rawLinks {
		feeds[l.to] = append(feeds[l.to], feedEdge{from: l.from, port: l.port})
	}

	wanted := make([]int64, len(drafts))
	hasWanted := make([]bool, len(drafts))
	var keyed []keyedGate
	for col := 1; col < len(cols); col++ {
		members := cols[col]
		keyed = keyed[:0]
		previous := int64(math.MinInt64) / 4
		for _, index := range members {
			feed := feeds[index]
			var chosen *feedEdge
			for i := range feed {
				if column(feed[i].from)+1 == col {
					chosen = &feed[i]
					break
				}
			}
			if chosen == nil && len(feed) > 0 {
				chosen = &feed[0]
			}
			if chosen != nil {
				want := top[chosen.from] + drafts[chosen.from].outOff - drafts[index].inOff[chosen.port]
				hasWanted[index] = true
				wanted[index] = want
				previous = want
				keyed = append(keyed, keyedGate{key: want, index: index})
			} else {
				keyed = append(keyed, keyedGate{key: previous, index: index})
			}
		}
		slices.SortStableFunc(keyed, func(a, b keyedGate) int {
			return cmp.Compare(a.key, b.key)
		})
		hasFloor := false
		var floor int64
		for i, item := range keyed {
			index := item.index
			var y int64
			switch {
			case hasWanted[index] && hasFloor:
				y = max(wanted[index], floor)
			case hasWanted[index]:
				y = wanted[index]
			case hasFloor:
				y = floor
			default:
				y = 0
			}
			top[index] = y
			floor = y + drafts[index].stack + rowGap
			hasFloor = true
			members[i] = index
		}
	}

	// Corridor routing for column-skipping wires.
	corridor := make([]int64, len(rawLinks))
	var taken []takenSegment
	var takenOverlap []overlapEntry
	var blockedRaw []interval
	var blockedMerged []interval
	for index, l := range rawLinks {
		fromCol, toCol := column(l.from), column(l.to)
		if toCol == fromCol+1 {
			continue
		}
		exitY := top[l.from] + drafts[l.from].outOff
		enterY := top[l.to] + drafts[l.to].inOff[l.port]
		takenOverlap = takenOverlap[:0]
		for _, seg := range taken {
			if seg.b >= fromCol && seg.a < toCol {
				takenOverlap = append(takenOverlap, overlapEntry{other: seg.other, net: seg.net})
			}
		}
		slices.SortFunc(takenOverlap, func(a, b overlapEntry) int {
			if a.other != b.other {
				return cmp.Compare(a.other, b.other)
			}
			return cmp.Compare(a.net, b.net)
		})
		takenFree := func(y int64) bool {
			lo := sort.Search(len(takenOverlap), func(i int) bool {
				return takenOverlap[i].other > y-trackStep
			})
			for _, entry := range takenOverlap[lo:] {
				if entry.other >= y+trackStep {
					break
				}
				if !(entry.net == l.from && entry.other == y) {
					return false
				}
			}
			return true
		}
		directFree := func(y int64) bool {
			if !takenFree(y) {
				return false
			}
			for _, colGates := range cols[fromCol+1 : toCol] {
				ci := sort.Search(len(colGates), func(i int) bool {
					g := colGates[i]
					return top[g]+drafts[g].stack+12 >= y
				})
				if ci < len(colGates) {
					g := colGates[ci]
					if y >= top[g]-12 {
						return false
					}
				}
			}
			return true
		}
		var y int64
		hasQuick := false
		if exitY == enterY {
			if directFree(exitY) {
				y = exitY
				hasQuick = true
			}
		} else {
			first, second := exitY, enterY
			if enterY < exitY {
				first, second = enterY, exitY
			}
			if directFree(first) {
				y = first
				hasQuick = true
			} else if directFree(second) {
				y = second
				hasQuick = true
			}
		}
		if !hasQuick {
			blockedRaw = blockedRaw[:0]
			for _, colGates := range cols[fromCol+1 : toCol] {
				for _, g := range colGates {
					blockedRaw = append(blockedRaw, interval{
						lo: top[g] - 12,
						hi: top[g] + drafts[g].stack + 12,
					})
				}
			}
			blockedMerged = blockedMerged[:0]
			var floor int64
			if len(blockedRaw) == 0 {
				floor = exitY + 1
			} else {
				slices.SortFunc(blockedRaw, func(a, b interval) int {
					if a.lo != b.lo {
						return cmp.Compare(a.lo, b.lo)
					}
					return cmp.Compare(a.hi, b.hi)
				})
				maxHi := int64(math.MinInt64)
				for _, iv := range blockedRaw {
					if iv.hi > maxHi {
						maxHi = iv.hi
					}
					if len(blockedMerged) > 0 && iv.lo <= blockedMerged[len(blockedMerged)-1].hi {
						last := &blockedMerged[len(blockedMerged)-1]
						if iv.hi > last.hi {
							last.hi = iv.hi
						}
						continue
					}
					blockedMerged = append(blockedMerged, iv)
				}
				floor = maxHi + 1
			}
			free := func(cand int64) bool {
				bi := sort.Search(len(blockedMerged), func(i int) bool {
					return blockedMerged[i].hi >= cand
				})
				if bi < len(blockedMerged) && cand >= blockedMerged[bi].lo {
					return false
				}
				return takenFree(cand)
			}
			cost := func(cand int64) int64 {
				c := abs64(cand-exitY) + abs64(cand-enterY)
				if cand != exitY {
					c++
				}
				if cand != enterY {
					c++
				}
				return c
			}
			yMin := min(exitY, enterY)
			yMax := max(exitY, enterY)
			hasBest := false
			var bestCost, bestY int64
			consider := func(cand int64) bool {
				c := cost(cand)
				if hasBest && (c > bestCost || (c == bestCost && cand >= bestY)) {
					return false
				}
				if free(cand) {
					hasBest = true
					bestCost = c
					bestY = cand
				}
				return true
			}
			for _, iv := range blockedRaw {
				for k := int64(0); k < 8; k++ {
					cand := iv.lo - 1 - k*trackStep
					if !consider(cand) && cand <= yMin {
						break
					}
				}
				for k := int64(0); k < 8; k++ {
					cand := iv.hi + 1 + k*trackStep
					if !consider(cand) && cand >= yMax {
						break
					}
				}
			}
			for k := int64(0); k < 64; k++ {
				cand := floor + k*trackStep
				if !consider(cand) && cand >= yMax {
					break
				}
			}
			if hasBest {
				y = bestY
			} else {
				y = floor
			}
		}
		taken = append(taken, takenSegment{other: y, a: fromCol, b: toCol - 1, net: l.from})
		corridor[index] = y
	}

	routed := make([]routedLink, len(rawLinks))
	for index, l := range rawLinks {
		p := pathDetour
		if column(l.to) == column(l.from)+1 {
			p = pathNext
		} else if corridor[index] == top[l.from]+drafts[l.from].outOff {
			p = pathThrough
		}
		routed[index] = routedLink{
			from:     l.from,
			to:       l.to,
			port:     l.port,
			path:     p,
			corridor: corridor[index],
		}
	}

	// Tracks: one per net climbing out of a gap, one per wire dropping in.
	gapTracks := make([][]trackKey, maxCol+1)
	for i := range routed {
		link := &routed[i]
		fromCol, toCol := column(link.from), column(link.to)
		if link.path != pathThrough {
			key := trackKey{id: link.from, isUp: true}
			tracks := gapTracks[fromCol]
			idx := slices.Index(tracks, key)
			if idx < 0 {
				idx = len(tracks)
				gapTracks[fromCol] = append(tracks, key)
			}
			link.up = idx
		}
		if link.path != pathNext {
			tracks := gapTracks[toCol-1]
			tracks = append(tracks, trackKey{id: link.to*16 + link.port, isUp: false})
			gapTracks[toCol-1] = tracks
			link.down = len(tracks) - 1
		}
	}
	orderTracks(routed, gapTracks, top, drafts, column)

	var highest int64
	hasHighest := false
	for i := range drafts {
		if !hasHighest || top[i] < highest {
			highest = top[i]
			hasHighest = true
		}
	}
	for i := range routed {
		if routed[i].path == pathDetour {
			cand := routed[i].corridor - 8
			if !hasHighest || cand < highest {
				highest = cand
				hasHighest = true
			}
		}
	}
	shift := head + 8 - highest
	for i := range top {
		top[i] += shift
	}
	for i := range routed {
		routed[i].corridor += shift
	}

	// Column widths and gaps.
	boxW := make([]int64, maxCol+1)
	rightPad := make([]int64, maxCol+1)
	leftPad := make([]int64, maxCol+1)
	for index := range drafts {
		d := &drafts[index]
		c := column(index)
		kind := net.Gates[index].Kind
		boxW[c] = max(boxW[c], exitDX(kind, d.w))
		var tagW int64
		if d.live {
			tagW = stubLen + pillW(d.result) + 6
		} else {
			tagW = draw.Measure(d.result, netFont, false) + 16
		}
		rightPad[c] = max(rightPad[c], tagW)
		for p := 0; p < d.namesLen; p++ {
			if d.names[p].valid {
				leftPad[c] = max(leftPad[c], pillW(d.names[p].text)+stubLen+10)
			}
		}
	}
	colX := make([]int64, maxCol+1)
	trackBase := make([]int64, maxCol+1)
	x := int64(8)
	if maxCol != 0 {
		x = max(leftPad[1], 8)
	}
	for col := 1; col <= maxCol; col++ {
		colX[col] = x
		x += boxW[col]
		if col < maxCol {
			x += rightPad[col]
			tracks := int64(len(gapTracks[col]))
			trackBase[col] = x + 6
			if tracks > 0 {
				x += 6 + (tracks-1)*trackStep + 14
			} else {
				x += 16
			}
			x += max(leftPad[col+1], 8)
		} else {
			x += rightPad[col]
		}
	}

	estWires := len(routed)
	estPills := 0
	estNets := 0
	estPts := len(routed) * 8
	estMuxData := 0
	for index := range drafts {
		d := &drafts[index]
		if net.Gates[index].Kind == KindMux && d.inLen > 1 {
			estMuxData += d.inLen - 1
		}
		for p := 0; p < d.namesLen; p++ {
			if d.names[p].valid {
				estPills++
				estWires++
				estPts += 4
			}
		}
		if d.live {
			estPills++
			estWires++
			estPts += 2
		} else {
			estNets++
		}
	}

	scene := &Scene{
		Width:     max(x, 64),
		HasTitle:  net.HasTitle,
		Title:     net.Title,
		TitleAt:   draw.Point{X: 0, Y: 20},
		HasFooter: net.HasFooter,
		Footer:    net.Footer,
		Gates:     make([]Symbol, 0, len(drafts)),
		Wires:     make([][]draw.Point, 0, estWires),
		Pills:     make([]Pill, 0, estPills),
		Nets:      make([]NetLabel, 0, estNets),
	}
	var muxDataSlab []int64
	if estMuxData > 0 {
		muxDataSlab = make([]int64, 0, estMuxData)
	}
	for index := range drafts {
		d := &drafts[index]
		gate := &net.Gates[index]
		gx, gy := colX[column(index)], top[index]
		var data []int64
		if gate.Kind == KindMux && d.inLen > 1 {
			mStart := len(muxDataSlab)
			for i := 1; i < d.inLen; i++ {
				muxDataSlab = append(muxDataSlab, gy+d.inOff[i])
			}
			data = muxDataSlab[mStart:len(muxDataSlab):len(muxDataSlab)]
		}
		scene.Gates = append(scene.Gates, Symbol{
			X:     gx,
			Y:     gy,
			W:     d.w,
			H:     d.h,
			Kind:  gate.Kind,
			Label: gate.Kind.Label(),
			Data:  data,
		})
	}

	// Gate-to-gate wires, with a dot wherever one net branches.
	ptSlab := make([]draw.Point, 0, estPts)
	netCounts := make([]int, len(drafts))
	for i := range routed {
		netCounts[routed[i].from]++
	}
	netWireSlab := make([][]draw.Point, len(routed))
	byNet := make([][][]draw.Point, len(drafts))
	off = 0
	for g, cnt := range netCounts {
		byNet[g] = netWireSlab[off : off : off+cnt]
		off += cnt
	}
	for i := range routed {
		link := &routed[i]
		from := &drafts[link.from]
		to := &drafts[link.to]
		fc, tc := column(link.from), column(link.to)
		kind := net.Gates[link.from].Kind
		fx := colX[fc]
		exitY := top[link.from] + from.outOff
		startX := fx + exitDX(kind, from.w)
		if kind.Invert() {
			startX -= bubbleRadius
		} else {
			startX -= 2
		}
		start := draw.Point{X: startX, Y: exitY}
		tx := colX[tc]
		enterY := top[link.to] + to.inOff[link.port]
		upX := trackBase[fc] + int64(link.up)*trackStep
		var downX int64
		if tc > 0 {
			downX = trackBase[tc-1] + int64(link.down)*trackStep
		}
		pStart := len(ptSlab)
		ptSlab = append(ptSlab, start)
		switch link.path {
		case pathNext:
			ptSlab = append(ptSlab, draw.Point{X: upX, Y: exitY}, draw.Point{X: upX, Y: enterY})
		case pathThrough:
			ptSlab = append(ptSlab, draw.Point{X: downX, Y: exitY}, draw.Point{X: downX, Y: enterY})
		case pathDetour:
			ptSlab = append(
				ptSlab,
				draw.Point{X: upX, Y: exitY},
				draw.Point{X: upX, Y: link.corridor},
				draw.Point{X: downX, Y: link.corridor},
				draw.Point{X: downX, Y: enterY},
			)
		}
		ptSlab = append(ptSlab, draw.Point{X: tx, Y: enterY})
		toKind := net.Gates[link.to].Kind
		ptSlab = appendTail(ptSlab, toKind, tx, top[link.to], to.w, to.h, link.port, enterY)
		pts := ptSlab[pStart:len(ptSlab):len(ptSlab)]
		byNet[link.from] = append(byNet[link.from], pts)
	}
	for _, paths := range byNet {
		if len(paths) == 0 {
			continue
		}
		if len(paths) >= 2 {
			scene.Dots = append(scene.Dots, draw.Junctions(paths)...)
		}
		scene.Wires = append(scene.Wires, paths...)
	}

	// Pins: inputs and tie-offs on the left, live-outs and net names on the right.
	for index := range drafts {
		d := &drafts[index]
		gate := &net.Gates[index]
		gx, gy := colX[column(index)], top[index]
		for port := 0; port < d.namesLen; port++ {
			pn := d.names[port]
			if !pn.valid {
				continue
			}
			entry := gy + d.inOff[port]
			w := pillW(pn.text)
			right := gx - stubLen
			scene.Pills = append(scene.Pills, Pill{
				X:    right - w,
				Y:    entry,
				W:    w,
				Text: pn.text,
				Role: pn.role,
			})
			pStart := len(ptSlab)
			ptSlab = append(ptSlab, draw.Point{X: right - 2, Y: entry}, draw.Point{X: gx, Y: entry})
			ptSlab = appendTail(ptSlab, gate.Kind, gx, gy, d.w, d.h, port, entry)
			scene.Wires = append(scene.Wires, ptSlab[pStart:len(ptSlab):len(ptSlab)])
		}
		exit := gx + exitDX(gate.Kind, d.w)
		exitY := gy + d.outOff
		if d.live {
			from := exit - 2
			if gate.Kind.Invert() {
				from = exit - bubbleRadius
			}
			pStart := len(ptSlab)
			ptSlab = append(ptSlab,
				draw.Point{X: from, Y: exitY},
				draw.Point{X: exit + stubLen + 2, Y: exitY},
			)
			scene.Wires = append(scene.Wires, ptSlab[pStart:len(ptSlab):len(ptSlab)])
			scene.Pills = append(scene.Pills, Pill{
				X:    exit + stubLen,
				Y:    exitY,
				W:    pillW(d.result),
				Text: d.result,
				Role: RoleOutput,
			})
		} else {
			scene.Nets = append(scene.Nets, NetLabel{
				X:    exit + 6,
				Y:    exitY - 6,
				Text: d.result,
			})
		}
	}

	// Bounds.
	right := scene.Width
	var bottom int64 = 32
	for i := range scene.Gates {
		gate := &scene.Gates[i]
		right = max(right, gate.X+exitDX(gate.Kind, gate.W)+8)
		bottom = max(bottom, gate.Y+gate.H+10)
	}
	for index := range drafts {
		bottom = max(bottom, top[index]+drafts[index].stack+10)
	}
	for _, path := range scene.Wires {
		for _, p := range path {
			right = max(right, p.X+8)
			bottom = max(bottom, p.Y+10)
		}
	}
	for i := range scene.Pills {
		pill := &scene.Pills[i]
		right = max(right, pill.X+pill.W+4)
		bottom = max(bottom, pill.Y+pillHeight/2+8)
	}
	for i := range scene.Nets {
		label := &scene.Nets[i]
		right = max(right, label.X+draw.Measure(label.Text, netFont, false)+6)
	}
	if scene.HasTitle {
		right = max(right, draw.Measure(scene.Title, 15.0, true)+16)
	}
	if scene.HasFooter {
		right = max(right, draw.Measure(scene.Footer, 12.0, false)+16)
	}
	if len(scene.Gates) == 0 {
		bottom = max(head, 32)
	}
	scene.Width = max(right, 64)
	scene.Height = max(bottom+foot, 32)
	scene.TitleAt = draw.Point{X: scene.Width / 2, Y: 20}
	scene.FooterAt = draw.Point{X: scene.Width / 2, Y: bottom + 20}
	return scene
}

func orderTracks(
	routed []routedLink,
	gapTracks [][]trackKey,
	top []int64,
	drafts []draft,
	column func(int) int,
) {
	gaps := len(gapTracks)
	hasMulti := false
	for _, tracks := range gapTracks {
		if len(tracks) >= 2 {
			hasMulti = true
			break
		}
	}
	if !hasMulti {
		return
	}
	arrCounts := make([]int, gaps)
	lvCounts := make([]int, gaps)
	for i := range routed {
		link := &routed[i]
		fc, tc := column(link.from), column(link.to)
		switch link.path {
		case pathNext:
			arrCounts[fc]++
			lvCounts[fc]++
		case pathThrough:
			arrCounts[tc-1]++
			lvCounts[tc-1]++
		case pathDetour:
			arrCounts[fc]++
			lvCounts[fc]++
			arrCounts[tc-1]++
			lvCounts[tc-1]++
		}
	}
	totalArr, totalLv := 0, 0
	for g := 0; g < gaps; g++ {
		totalArr += arrCounts[g]
		totalLv += lvCounts[g]
	}
	arrSlab := make([]gapTrackEvent, totalArr)
	lvSlab := make([]gapTrackEvent, totalLv)
	arriving := make([][]gapTrackEvent, gaps)
	leaving := make([][]gapTrackEvent, gaps)
	offA, offL := 0, 0
	for g := 0; g < gaps; g++ {
		arriving[g] = arrSlab[offA : offA : offA+arrCounts[g]]
		offA += arrCounts[g]
		leaving[g] = lvSlab[offL : offL : offL+lvCounts[g]]
		offL += lvCounts[g]
	}
	for i := range routed {
		link := &routed[i]
		fc, tc := column(link.from), column(link.to)
		exitY := top[link.from] + drafts[link.from].outOff
		enterY := top[link.to] + drafts[link.to].inOff[link.port]
		net := link.from
		switch link.path {
		case pathNext:
			arriving[fc] = append(arriving[fc], gapTrackEvent{row: exitY, track: link.up, net: net})
			leaving[fc] = append(leaving[fc], gapTrackEvent{row: enterY, track: link.up, net: net})
		case pathThrough:
			arriving[tc-1] = append(arriving[tc-1], gapTrackEvent{row: exitY, track: link.down, net: net})
			leaving[tc-1] = append(leaving[tc-1], gapTrackEvent{row: enterY, track: link.down, net: net})
		case pathDetour:
			arriving[fc] = append(arriving[fc], gapTrackEvent{row: exitY, track: link.up, net: net})
			leaving[fc] = append(leaving[fc], gapTrackEvent{row: link.corridor, track: link.up, net: net})
			arriving[tc-1] = append(arriving[tc-1], gapTrackEvent{row: link.corridor, track: link.down, net: net})
			leaving[tc-1] = append(leaving[tc-1], gapTrackEvent{row: enterY, track: link.down, net: net})
		}
	}
	placedByGap := make([][]int, gaps)
	for gap, tracks := range gapTracks {
		n := len(tracks)
		if n < 2 {
			continue
		}
		before := make([][]int, n)
		needs := make([]int, n)
		leave := leaving[gap]
		slices.SortStableFunc(leave, func(a, b gapTrackEvent) int {
			return cmp.Compare(a.row, b.row)
		})
		for _, arr := range arriving[gap] {
			lo := sort.Search(len(leave), func(i int) bool {
				return leave[i].row > arr.row-trackStep
			})
			for _, lv := range leave[lo:] {
				if lv.row >= arr.row+trackStep {
					break
				}
				if arr.net != lv.net && arr.track != lv.track && !slices.Contains(before[arr.track], lv.track) {
					before[arr.track] = append(before[arr.track], lv.track)
					needs[lv.track]++
				}
			}
		}
		placed := make([]int, n)
		for i := range placed {
			placed[i] = -1
		}
		for next := 0; next < n; next++ {
			pick := -1
			for t := 0; t < n; t++ {
				if placed[t] == -1 && needs[t] == 0 {
					pick = t
					break
				}
			}
			if pick < 0 {
				for t := 0; t < n; t++ {
					if placed[t] == -1 {
						pick = t
						break
					}
				}
			}
			placed[pick] = next
			for _, later := range before[pick] {
				if needs[later] > 0 {
					needs[later]--
				}
			}
		}
		placedByGap[gap] = placed
	}
	for i := range routed {
		link := &routed[i]
		if link.path != pathThrough {
			if placed := placedByGap[column(link.from)]; placed != nil {
				link.up = placed[link.up]
			}
		}
		if link.path != pathNext {
			if placed := placedByGap[column(link.to)-1]; placed != nil {
				link.down = placed[link.down]
			}
		}
	}
}

func pillW(text string) int64 {
	return max(draw.Snap(draw.Measure(text, labelFont, true)+16), 24)
}

func buildWriters(net *Netlist) map[string]int {
	m := make(map[string]int, len(net.Gates))
	for index := range net.Gates {
		for _, out := range net.Gates[index].Outputs {
			m[out] = index
		}
	}
	return m
}

func buildDrafts(net *Netlist, writers map[string]int) []draft {
	consumed := make(map[string]struct{}, len(net.Gates)*2)
	for i := range net.Gates {
		for _, input := range net.Gates[i].Inputs {
			if name, ok := operandName(input); ok {
				consumed[name] = struct{}{}
			}
		}
	}
	out := make([]draft, len(net.Gates))
	for i := range net.Gates {
		gate := &net.Gates[i]
		w, h := body(gate.Kind)
		n := max(len(gate.Inputs), 1)
		d := &out[i]
		d.w = w
		d.h = h
		d.inLen = fillEntryOffsets(&d.inOff, gate.Kind, h, n)
		stack := h
		for j := 0; j < d.inLen; j++ {
			if d.inOff[j] > stack {
				stack = d.inOff[j]
			}
		}
		d.stack = stack
		d.outOff = h / 2
		if len(gate.Outputs) > 0 {
			d.result = gate.Outputs[0]
		}
		_, isConsumed := consumed[d.result]
		d.live = !isConsumed
		d.namesLen = min(len(gate.Inputs), maxPorts)
		for j := 0; j < d.namesLen; j++ {
			d.names[j] = primaryLabel(gate.Inputs[j], writers)
		}
	}
	return out
}

func primaryLabel(input Operand, writers map[string]int) pinName {
	if input.IsConst {
		return pinName{text: strconv.FormatInt(input.Const, 10), role: RoleConst, valid: true}
	}
	if _, ok := writers[input.Name]; !ok {
		return pinName{text: input.Name, role: RoleInput, valid: true}
	}
	return pinName{}
}

func buildLinks(net *Netlist, writers map[string]int) []rawLink {
	var out []rawLink
	for index := range net.Gates {
		gate := &net.Gates[index]
		for port, input := range gate.Inputs {
			name, ok := operandName(input)
			if !ok {
				continue
			}
			src, exists := writers[name]
			if !exists {
				continue
			}
			if src < index {
				out = append(out, rawLink{from: src, to: index, port: port})
			}
		}
	}
	return out
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
