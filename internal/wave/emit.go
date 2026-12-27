package wave

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
	"github.com/eaSyMaxSU/TheGreatWave/internal/svgw"
	"github.com/eaSyMaxSU/TheGreatWave/internal/width"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

type evPoint struct {
	name string
	x    float64
	y    float64
}

type laneNodes struct {
	origins []nodeOrigin
	symbols int
	slots   []scan.Slot
}

// Layout holds palette-independent wave compilation and canvas measurements
// produced by ComputeLayout and reused across WriteThemed calls.
type Layout struct {
	waves     []waveOut
	nodes     []laneNodes
	clocks    []clockKey
	clocksBuf [2]clockKey
	hatch     bool
	estTotal  int
	xmax      float64
	xg        float64
	width     float64
	height    int64
	yhead     int64
	yh0       int64
	yf0       int64
}

func computeLayout(doc *Doc) (*Layout, *errs.Error) {
	n := int64(len(doc.Lanes))
	waves := make([]waveOut, len(doc.Lanes))
	var nodes []laneNodes
	xmax := 0.0
	winWidth := float64(max(doc.XMaxCfg-doc.XMin, 0))

	for idx := range doc.Lanes {
		lane := &doc.Lanes[idx]
		var slots []scan.Slot
		var slotErr *scan.SlotError
		if lane.HasNode {
			slots, slotErr = scan.NodeSlots(lane.Node)
		}

		var origins []nodeOrigin
		symCount := 0
		w := &waves[idx]
		switch lane.Body.Kind {
		case scan.BodyWave:
			var passSlots []scan.Slot
			if slotErr == nil {
				passSlots = slots
			}
			var err *errs.Error
			origins, symCount, err = compileWindowInto(
				w,
				lane.Body.Text,
				lane.Period,
				doc.HScale,
				lane.Phase*2.0+float64(doc.XMin),
				winWidth,
				len(lane.Data) > 0,
				passSlots,
			)
			if err != nil {
				return nil, err
			}
			xmax = math.Max(xmax, float64(visibleBricks(w))+fracDX(lane.Phase, doc.XMin)/float64(scan.XS))
		case scan.BodyPath:
			ext, err := pathExtent(lane.Body.Text)
			if err != nil {
				return nil, err
			}
			xmax = math.Max(xmax, ext*lane.Period*float64(doc.HScale)*2.0-lane.Phase*2.0-float64(doc.XMin))
		}

		if lane.HasNode {
			if slotErr != nil {
				return nil, errs.Errorf(lane.NodeAt+slotErr.Rel, "lane %s: %s", laneLabel(lane.Name), slotErr.Message)
			}
			count := len(slots)
			var extent float64
			if w.hasWave {
				extra := max(count-symCount, 0)
				extent = float64(w.length) + float64(extra)*lane.Period*float64(doc.HScale)*2.0
			} else {
				extent = float64(count) * lane.Period * float64(doc.HScale) * 2.0
			}
			xmax = math.Max(xmax, extent-lane.Phase*2.0-float64(doc.XMin))
			if nodes == nil {
				nodes = make([]laneNodes, len(doc.Lanes))
			}
			nodes[idx] = laneNodes{
				origins: origins,
				symbols: symCount,
				slots:   slots,
			}
		}
	}

	xmax = math.Min(math.Max(xmax, 0.0), winWidth)
	plotWidth := xmax * float64(scan.XS)

	for _, capPtr := range []*scan.Cap{&doc.Head, &doc.Foot} {
		for _, tickPtr := range []*scan.Tick{&capPtr.Tick, &capPtr.Tock} {
			if tickPtr.Kind == scan.TickSeries {
				endVal := tickPtr.Offset + tickPtr.Step*(xmax/(2.0*float64(doc.HScale))+1.0)
				if math.IsNaN(endVal) || math.IsInf(endVal, 0) {
					return nil, errs.New(0, "tick series exceeds finite range").With("wave.tick_overflow", "Reduce the tick start or step, or narrow @bounds.")
				}
			}
		}
	}

	maxLabel := 0.0
	for i := range doc.Lanes {
		lane := &doc.Lanes[i]
		lw := width.TextWidth(lane.Name, 12.0) + float64(lane.Indent)
		if lw > maxLabel {
			maxLabel = lw
		}
	}
	xg := math.Ceil((maxLabel-float64(scan.TGO)+12.0)/float64(scan.XS)) * float64(scan.XS)
	yh0, yh1 := capMargins(&doc.Head)
	yf0, yf1 := capMargins(&doc.Foot)
	gy := n * scan.YO

	captionWidth := 0.0
	if doc.Head.HasText {
		captionWidth = math.Max(captionWidth, width.TextWidth(doc.Head.Text, 14.0))
	}
	if doc.Foot.HasText {
		captionWidth = math.Max(captionWidth, width.TextWidth(doc.Foot.Text, 14.0))
	}
	xg = math.Ceil(math.Max(xg, (captionWidth-plotWidth)/2.0+16.0))

	tickRoom := 0.0
	ticks, tocks := tickCounts(xmax, doc.HScale)
	for _, capPtr := range []*scan.Cap{&doc.Head, &doc.Foot} {
		tw := math.Max(tickWidth(&capPtr.Tick, ticks), tickWidth(&capPtr.Tock, tocks))/2.0 + 8.0
		if tw > tickRoom {
			tickRoom = tw
		}
	}
	xg = math.Ceil(math.Max(xg, tickRoom))
	right := math.Max(20.0, math.Max((captionWidth-plotWidth)/2.0+16.0, tickRoom))
	totalWidth := math.Max(xg+plotWidth+right, 40.0)
	yhead := 12 + yh0 + yh1
	totalHeight := max(gy+yhead+yf0+yf1+12, 24)

	layout := &Layout{
		waves:  waves,
		nodes:  nodes,
		xmax:   xmax,
		xg:     xg,
		width:  totalWidth,
		height: totalHeight,
		yhead:  yhead,
		yh0:    yh0,
		yf0:    yf0,
	}
	clocks := layout.clocksBuf[:0]
	hatch := false
	estBody := 256
	for idx := range doc.Lanes {
		estBody += 200
		w := &waves[idx]
		if w.hasWave {
			estBody += len(w.pats)*340 + len(w.markers)*80
			if w.hasHatch || w.hasClock {
				dx := fracDX(doc.Lanes[idx].Phase, doc.XMin)
				end := w.skip + int64(math.Max(math.Ceil((plotWidth-dx)/float64(scan.XS)), 0.0))
				collectWaveDefs(w.pats, w.skip, end, &hatch, &clocks)
			}
		}
	}
	layout.clocks = clocks
	layout.hatch = hatch
	layout.estTotal = 1200 + len(doc.Lanes)*16 + len(clocks)*256 + estBody + len(doc.Groups)*192
	return layout, nil
}

func codeNeedsHatch(c code) bool {
	if c.kind == codeX {
		return true
	}
	if c.kind == codeSoft {
		return getEndKind(c.a).kind == endX || getEndKind(c.b).kind == endX
	}
	return false
}

func collectWaveDefs(pats []pat, skip, end int64, hatch *bool, clocks *[]clockKey) {
	if end <= skip {
		return
	}
	for i := range pats {
		p := &pats[i]
		if p.at >= end {
			break
		}
		switch p.kind {
		case patFill:
			lo := max(p.at, skip)
			hi := min(p.at+p.extra, end)
			if lo < hi && codeNeedsHatch(p.s0) {
				*hatch = true
			}
		case patLead:
			if p.at >= skip && codeNeedsHatch(p.s0) {
				*hatch = true
			}
			if p.extra > 0 {
				start := p.at + 1
				lo := max(start, skip)
				hi := min(start+p.extra, end)
				if lo < hi && codeNeedsHatch(p.s1) {
					*hatch = true
				}
			}
		case patClock:
			period := 2 * (p.extra + 1)
			total := p.times * period
			hi := min(p.at+total, end)
			lo := max(p.at, skip)
			if lo < hi && total > 0 {
				key := clockKey{s0: p.s0, s1: p.s1, s2: p.s2, s3: p.s3, extra: p.extra}
				found := false
				for j := range *clocks {
					if (*clocks)[j] == key {
						found = true
						break
					}
				}
				if !found {
					*clocks = append(*clocks, key)
				}
				if p.at+total <= end && codeNeedsHatch(p.s3) {
					*hatch = true
				}
			}
		}
	}
}

func labelRoom(span float64) float64 {
	return math.Max(span-10, 1)
}

func writeThemed(doc *Doc, layout *Layout, out []byte, indent uint8, s *scheme.Scheme) ([]byte, *errs.Error) {
	n := int64(len(doc.Lanes))
	gy := n * scan.YO
	plotWidth := layout.xmax * float64(scan.XS)

	out = out[:0]
	if cap(out) < layout.estTotal {
		out = make([]byte, 0, layout.estTotal)
	}

	var offsets offsetList

	var grid gridSpec
	hasGrid := false
	if doc.Marks && gy > 0 {
		grid, hasGrid = gridGeom(doc.HScale, layout.xmax, gy)
	}

	out = append(out, `<svg xmlns="http://www.w3.org/2000/svg" class="tgw" role="img" aria-labelledby="`...)
	offsets.push(len(out))
	out = append(out, `diagram-title" width="`...)
	out = svgw.AppendF64(out, layout.width)
	out = append(out, `" height="`...)
	out = svgw.AppendI64(out, layout.height)
	out = append(out, `" viewBox="0 0 `...)
	out = svgw.AppendF64(out, layout.width)
	out = append(out, ' ')
	out = svgw.AppendI64(out, layout.height)
	out = append(out, `" overflow="hidden" font-family="Inter, system-ui, -apple-system, BlinkMacSystemFont, Segoe UI, sans-serif" font-size="12" fill="`...)
	out = append(out, s.Text...)
	out = append(out, `" stroke-linejoin="round"><title id="`...)
	offsets.push(len(out))
	out = append(out, `diagram-title">`...)
	if doc.Head.HasText {
		out = svgw.AppendEsc(out, doc.Head.Text)
	} else {
		out = append(out, `Signal timing diagram`...)
	}
	out = append(out, `</title><desc>`...)
	out = svgw.AppendI64(out, n)
	out = append(out, ` signal lanes`...)
	for i := range doc.Lanes {
		if doc.Lanes[i].Name != "" {
			out = append(out, `; `...)
			out = svgw.AppendEsc(out, doc.Lanes[i].Name)
		}
	}
	out = append(out, `</desc><defs>`...)
	if len(doc.Edges) > 0 {
		out = writeMarkers(out, &offsets, s)
	}
	if layout.hatch {
		out = append(out, `<pattern id="`...)
		offsets.push(len(out))
		out = append(out, `xh" width="6" height="6" patternUnits="userSpaceOnUse"><rect width="6" height="6" fill="`...)
		out = append(out, s.HatchFill...)
		out = append(out, `"/><path d="M-1,1 L1,-1 M0,6 L6,0 M5,7 L7,5" fill="none" stroke="`...)
		out = append(out, s.HatchLine...)
		out = append(out, `" stroke-width="0.7"/></pattern>`...)
	}
	for i, key := range layout.clocks {
		offsets.push(len(out) + len(`<pattern id="`))
		out = writeClockPattern(out, i, key, s.Ink)
	}
	out = clipRect(out, &offsets, "lane-clip", -4.0, -4.0, plotWidth+4.5, float64(scan.YS)+8.0)
	out = clipRect(out, &offsets, "lane-crop", 0.0, -4.0, plotWidth+0.5, float64(scan.YS)+8.0)
	leftClip := -4.0
	if doc.XMin > 0 {
		leftClip = 0.0
	}
	out = clipRect(out, &offsets, "plot-clip", leftClip, -4.0, plotWidth-leftClip+0.5, float64(gy)+8.0)
	if hasGrid {
		out = append(out, `<pattern id="`...)
		offsets.push(len(out))
		out = append(out, `gd" width="`...)
		out = svgw.AppendI64(out, grid.step)
		out = append(out, `" height="`...)
		out = svgw.AppendI64(out, grid.height)
		out = append(out, `" patternUnits="userSpaceOnUse"><path d="M0.5,0 V`...)
		out = svgw.AppendI64(out, grid.height)
		out = append(out, `" fill="none" stroke="`...)
		out = append(out, s.Grid...)
		out = append(out, `" stroke-width="1" stroke-dasharray="2,4"/></pattern>`...)
	}
	out = append(out, `</defs><rect width="`...)
	out = svgw.AppendF64(out, layout.width)
	out = append(out, `" height="`...)
	out = svgw.AppendI64(out, layout.height)
	out = append(out, `" fill="`...)
	out = append(out, s.Paper...)
	out = append(out, `"/><g transform="translate(`...)
	out = svgw.AppendF64(out, layout.xg+0.5)
	out = append(out, ',')
	out = svgw.AppendF64(out, float64(layout.yhead)+0.5)
	out = append(out, `)">`...)
	if hasGrid {
		out = append(out, `<rect x="0" y="0" width="`...)
		out = svgw.AppendF64(out, grid.width)
		out = append(out, `" height="`...)
		out = svgw.AppendI64(out, grid.height)
		out = append(out, `" fill="url(#`...)
		offsets.push(len(out))
		out = append(out, `gd)" stroke="none"/>`...)
	}

	paint := wavePaint{
		body:   out,
		clocks: layout.clocks[:len(layout.clocks):len(layout.clocks)],
		hatch:  layout.hatch,
		scheme: s,
	}
	var stackEvents [8]evPoint
	events := stackEvents[:0]

	for idx := range doc.Lanes {
		lane := &doc.Lanes[idx]
		y := scan.Y0 + int64(idx)*scan.YO
		paint.body = append(paint.body, `<g transform="translate(0,`...)
		paint.body = svgw.AppendI64(paint.body, y)
		paint.body = append(paint.body, `)"><text x="`...)
		paint.body = svgw.AppendI64(paint.body, scan.TGO)
		paint.body = append(paint.body, `" y="`...)
		paint.body = svgw.AppendI64(paint.body, scan.YM)
		paint.body = append(paint.body, `" text-anchor="end" fill="`...)
		paint.body = append(paint.body, s.Label...)
		paint.body = append(paint.body, `" font-weight="500" xml:space="preserve">`...)
		paint.body = svgw.AppendEsc(paint.body, lane.Name)
		clipID := "lane-clip"
		if lane.Phase*2.0+float64(doc.XMin) > 0.0 {
			clipID = "lane-crop"
		}
		paint.pushURLRef(&offsets, `</text><g clip-path="url(#`, clipID)
		paint.body = append(paint.body, `)">`...)

		dx := fracDX(lane.Phase, doc.XMin)
		paint.body = append(paint.body, `<g transform="translate(`...)
		paint.body = svgw.AppendF64(paint.body, dx)
		paint.body = append(paint.body, `)">`...)

		w := &layout.waves[idx]
		if w.hasWave {
			end := w.skip + int64(math.Max(math.Ceil((plotWidth-dx)/float64(scan.XS)), 0.0))
			paintWave(&paint, &offsets, w.pats, w.skip, end)
			from := min(w.unseen, len(lane.Data))
			for i, mx := range w.markers {
				if mx+dx < 0.0 || mx+dx > plotWidth {
					continue
				}
				if from+i < len(lane.Data) {
					lbl := lane.Data[from+i]
					paint.body = append(paint.body, `<text x="`...)
					paint.body = svgw.AppendF64(paint.body, mx)
					paint.body = append(paint.body, `" y="`...)
					paint.body = svgw.AppendI64(paint.body, scan.YM)
					paint.body = append(paint.body, `" text-anchor="middle" xml:space="preserve"`...)
					room := labelRoom(w.markerWidths[i])
					if width.TextWidth(lbl, 12.0) > room {
						paint.body = append(paint.body, ` textLength="`...)
						paint.body = svgw.AppendF64(paint.body, room)
						paint.body = append(paint.body, `" lengthAdjust="spacingAndGlyphs"`...)
					}
					paint.body = append(paint.body, '>')
					paint.body = svgw.AppendEsc(paint.body, lbl)
					paint.body = append(paint.body, `</text>`...)
				}
			}
		}
		paint.body = append(paint.body, `</g>`...)

		if lane.Body.Kind == scan.BodyPath {
			sx := 2.0 * float64(scan.XS) * lane.Period * float64(doc.HScale)
			sy := -float64(scan.YS)
			stroke := 1.0 / math.Max(math.Abs(sx), math.Abs(sy))
			paint.body = append(paint.body, `<g transform="translate(`...)
			paint.body = svgw.AppendF64(paint.body, -(lane.Phase*2.0+float64(doc.XMin))*float64(scan.XS))
			paint.body = append(paint.body, ',')
			paint.body = svgw.AppendI64(paint.body, scan.YS)
			paint.body = append(paint.body, `) scale(`...)
			paint.body = svgw.AppendF64(paint.body, sx)
			paint.body = append(paint.body, ',')
			paint.body = svgw.AppendF64(paint.body, sy)
			paint.body = append(paint.body, `)"><path fill="none" stroke="`...)
			paint.body = append(paint.body, s.Ink...)
			paint.body = append(paint.body, `" stroke-width="`...)
			paint.body = svgw.AppendF64(paint.body, stroke)
			paint.body = append(paint.body, `" d="`...)
			paint.body = svgw.AppendEsc(paint.body, lane.Body.Text)
			paint.body = append(paint.body, `"/></g>`...)
		}

		if lane.HasOver {
			paint.body = drawOU(
				paint.body,
				lane.Over,
				false,
				lane.Period*float64(doc.HScale),
				lane.Phase+float64(doc.XMin)/2.0,
				plotWidth,
				s,
			)
		}
		if lane.HasUnder {
			paint.body = drawOU(
				paint.body,
				lane.Under,
				true,
				lane.Period*float64(doc.HScale),
				lane.Phase+float64(doc.XMin)/2.0,
				plotWidth,
				s,
			)
		}
		if w.hasWave {
			for _, gx := range w.gaps {
				if gx >= 0.0 && gx <= plotWidth {
					paint.body = drawGap(paint.body, gx, s)
				}
			}
		}
		paint.body = append(paint.body, `</g></g>`...)

		if layout.nodes != nil {
			ln := &layout.nodes[idx]
			if ln.slots != nil {
				phase := lane.Phase*2.0 + float64(doc.XMin)
				origins := ln.origins
				symCount := ln.symbols
				originIdx := 0
				for pos := range ln.slots {
					if ln.slots[pos].Skip {
						continue
					}
					var origin float64
					if originIdx < len(origins) && origins[originIdx].slotIdx == pos {
						origin = origins[originIdx].origin
						originIdx++
					} else {
						var start float64
						var extra int
						if w.hasWave {
							start = float64(w.length) * float64(scan.XS)
							if pos > symCount {
								extra = pos - symCount
							}
						} else {
							extra = pos
						}
						origin = start + float64(scan.XS)*2.0*float64(extra)*lane.Period*float64(doc.HScale)
					}
					x := origin - float64(scan.XS)*phase + float64(scan.XLabel)
					y := float64(idx)*float64(scan.YO) + float64(scan.Y0) + float64(scan.YS)*0.5
					events = append(events, evPoint{
						name: ln.slots[pos].Name,
						x:    x,
						y:    y,
					})
				}
			}
		}
	}

	paint.pushURLRef(&offsets, `<g clip-path="url(#`, `plot-clip)">`)
	if err := writeArcs(&paint, &offsets, doc, events, plotWidth, s); err != nil {
		return nil, err
	}
	if doc.HasGaps {
		paint.body = drawGapString(paint.body, doc.Gaps, n, doc.HScale, doc.XMin, plotWidth, s)
	}
	paint.body = append(paint.body, `</g>`...)
	paint.body = writeCaption(paint.body, &doc.Head, true, layout.xmax, gy, layout.yh0, doc.HScale, s)
	paint.body = writeCaption(paint.body, &doc.Foot, false, layout.xmax, gy, layout.yf0, doc.HScale, s)

	if len(doc.Groups) == 0 {
		paint.body = append(paint.body, `</g><g></g></svg>`...)
	} else {
		paint.body = append(paint.body, `</g>`...)
		paint.body = writeGroups(paint.body, doc, layout.yhead, s)
		paint.body = append(paint.body, `</svg>`...)
	}

	out = svgw.ScopeFixedIDs(paint.body, offsets.slice())
	if indent > 0 {
		return svgw.Prettify(out, indent), nil
	}
	return out, nil
}

func clipRect(out []byte, offsets *offsetList, id string, x, y, w, h float64) []byte {
	out = append(out, `<clipPath id="`...)
	offsets.push(len(out))
	out = append(out, id...)
	out = append(out, `" clipPathUnits="userSpaceOnUse"><rect x="`...)
	out = svgw.AppendF64(out, x)
	out = append(out, `" y="`...)
	out = svgw.AppendF64(out, y)
	out = append(out, `" width="`...)
	out = svgw.AppendF64(out, math.Max(w, 0.0))
	out = append(out, `" height="`...)
	out = svgw.AppendF64(out, math.Max(h, 0.0))
	return append(out, `"/></clipPath>`...)
}

func capMargins(c *scan.Cap) (int64, int64) {
	hasTick := c.Tick.Kind != scan.TickOff || c.Tock.Kind != scan.TickOff
	var y0, y1 int64
	if hasTick {
		y0 = 20
	}
	if c.HasText {
		y1 = 36
	}
	return y0, y1
}

func fracDX(phase float64, xmin int64) float64 {
	phaseBricks := phase*2.0 + float64(xmin)
	return (math.Floor(math.Max(phaseBricks, 0.0)) - phaseBricks) * float64(scan.XS)
}

type gridSpec struct {
	step   int64
	width  float64
	height int64
}

func gridGeom(hscale int32, xmax float64, gy int64) (gridSpec, bool) {
	step := 2 * int64(hscale) * scan.XS
	if step <= 0 || gy <= 0 {
		return gridSpec{}, false
	}
	return gridSpec{
		step:   step,
		width:  xmax*float64(scan.XS) + 1.0,
		height: gy,
	}, true
}

func writeMarkers(body []byte, offsets *offsetList, s *scheme.Scheme) []byte {
	body = append(body, `<marker id="`...)
	offsets.push(len(body))
	body = append(body, `arrowhead" viewBox="0 -4 11 8" refX="11" refY="0" markerWidth="8" markerHeight="6" orient="auto" markerUnits="strokeWidth"><path d="M0,-4 L11,0 L0,4 Z" fill="`...)
	body = append(body, s.Bracket...)
	body = append(body, `"/></marker><marker id="`...)
	offsets.push(len(body))
	body = append(body, `arrowtail" viewBox="-11 -4 11 8" refX="-11" refY="0" markerWidth="8" markerHeight="6" orient="auto" markerUnits="strokeWidth"><path d="M0,-4 L-11,0 L0,4 Z" fill="`...)
	body = append(body, s.Bracket...)
	body = append(body, `"/></marker><marker id="`...)
	offsets.push(len(body))
	body = append(body, `tee" viewBox="0 0 2 6" refX="1" refY="3" markerWidth="2" markerHeight="6" orient="auto"><path d="M1,0 L1,6" stroke="`...)
	body = append(body, s.Bracket...)
	return append(body, `" stroke-width="2"/></marker>`...)
}

func drawGap(body []byte, x float64, s *scheme.Scheme) []byte {
	body = append(body, `<g transform="translate(`...)
	body = svgw.AppendF64(body, x)
	body = append(body, `)"><path d="M-5,22 C0,22 0,-2 5,-2" fill="none" stroke="`...)
	body = append(body, s.Paper...)
	body = append(body, `" stroke-width="6"/><path d="M-7,22 C-2,22 -2,-2 3,-2" fill="none" stroke="`...)
	body = append(body, s.Ink...)
	body = append(body, `" stroke-width="1"/><path d="M-3,22 C2,22 2,-2 7,-2" fill="none" stroke="`...)
	body = append(body, s.Ink...)
	return append(body, `" stroke-width="1"/></g>`...)
}

func drawOU(body []byte, text string, under bool, period, phase, plotWidth float64, s *scheme.Scheme) []byte {
	if len(text) == 0 || plotWidth <= 0.0 {
		return body
	}
	step := period * 2.0 * float64(scan.XS)
	xoff := -phase * 2.0 * float64(scan.XS)
	body = append(body, `<g transform="translate(0,`...)
	if under {
		body = svgw.AppendI64(body, scan.YS)
	} else {
		body = append(body, '0')
	}
	body = append(body, `)" fill="none" stroke-width="3">`...)

	hasStart := false
	from := 0.0
	color := s.InkFull
	for i := 0; i < len(text); i++ {
		sym := text[i]
		x := float64(i)*step + xoff
		if x > plotWidth+7.0 {
			if hasStart {
				body = ouSpan(body, from, x, color, false, plotWidth)
				hasStart = false
			}
			break
		}
		if sym != '.' {
			if hasStart {
				body = ouSpan(body, from, x, color, !under, plotWidth)
				hasStart = false
			}
			if sym != '0' {
				hasStart = true
				from = x + 12.0
				color = s.Mark(sym)
			}
		}
	}
	if hasStart {
		body = ouSpan(body, from, float64(len(text))*step+xoff, color, false, plotWidth)
	}
	return append(body, `</g>`...)
}

func ouSpan(body []byte, start, end float64, color string, arrow bool, plotWidth float64) []byte {
	x1 := math.Max(start, 0.0)
	x2 := math.Min(end, plotWidth)
	if x1 < x2 {
		body = append(body, `<line stroke="`...)
		body = append(body, color...)
		body = append(body, `" x1="`...)
		body = svgw.AppendF64(body, x1)
		body = append(body, `" x2="`...)
		body = svgw.AppendF64(body, x2)
		body = append(body, `" y1="0" y2="0"/>`...)
	}
	if arrow && end >= 0.0 && end <= plotWidth && start < end {
		body = append(body, `<path fill="`...)
		body = append(body, color...)
		body = append(body, `" stroke="none" d="M`...)
		body = svgw.AppendF64(body, end-7.0)
		body = append(body, `,0 l7,7 v-7 z"/>`...)
	}
	return body
}

type arcLabel struct {
	x    float64
	y    float64
	text string
}

func writeArcs(paint *wavePaint, offsets *offsetList, doc *Doc, events []evPoint, plotWidth float64, s *scheme.Scheme) *errs.Error {
	if len(doc.Edges) == 0 && len(events) == 0 {
		return nil
	}
	var labels []arcLabel
	if len(doc.Edges) > 0 {
		lookup := make(map[string]evPoint, len(events))
		defined := make([]string, 0, len(events))
		for _, ev := range events {
			if _, exists := lookup[ev.name]; !exists {
				lookup[ev.name] = ev
				defined = append(defined, ev.name)
			}
		}
		for i := range doc.Edges {
			edge := &doc.Edges[i]
			a, okA := lookup[edge.From]
			b, okB := lookup[edge.To]
			if !okA || !okB {
				var missing []string
				if !okA {
					missing = append(missing, edge.From)
				}
				if edge.To != edge.From && !okB {
					missing = append(missing, edge.To)
				}
				nodes := "none"
				if len(defined) > 0 {
					nodes = strings.Join(defined, " ")
				}
				return errs.Errorf(
					edge.Offset,
					"%s: node %s is not defined; nodes are %s",
					edgeSentence(edge),
					strings.Join(missing, " and "),
					nodes,
				).With("wave.undefined_node", "Name "+strings.Join(missing, " and ")+" in a node mask at the intended cycle.")
			}
			if math.Max(a.x, b.x) < 0.0 || math.Min(a.x, b.x) > plotWidth {
				continue
			}
			lx, ly, ok := writeArcPath(paint, offsets, edge.Shape, a.x, a.y, b.x, b.y, edge.Label != "", s)
			if !ok {
				return errs.Errorf(edge.Offset, "%s: unknown connector %s", edgeSentence(edge), edge.Shape)
			}
			if edge.Label != "" {
				labels = append(labels, arcLabel{x: lx, y: ly, text: edge.Label})
			}
		}
	}
	for _, ev := range events {
		if showNodeLabel(ev.name) && ev.x >= 0.0 && ev.x <= plotWidth {
			paint.body = drawArcLabel(paint.body, ev.x, ev.y, ev.name, doc.ArcFont, s)
		}
	}
	for _, lbl := range labels {
		half := width.TextWidth(lbl.text, doc.ArcFont)/2.0 + 3.0
		lx := math.Min(math.Max(lbl.x, half), math.Max(plotWidth-half, half))
		paint.body = drawArcLabel(paint.body, lx, lbl.y, lbl.text, doc.ArcFont, s)
	}
	return nil
}

func showNodeLabel(name string) bool {
	if len(name) == 0 {
		return false
	}
	first, w := utf8.DecodeRuneInString(name)
	if w < len(name) {
		return true
	}
	return !isUnicodeUpper(first)
}

func isUnicodeUpper(r rune) bool {
	// Match Rust char::is_uppercase (Unicode Uppercase property = Lu | Other_Uppercase).
	if r < 0x80 {
		return r >= 'A' && r <= 'Z'
	}
	return unicode.IsUpper(r) || unicode.Is(unicode.Other_Uppercase, r)
}

func laneLabel(name string) string {
	if strings.TrimSpace(name) == "" {
		return "unnamed"
	}
	return rustDebugStr(name)
}

func edgeSentence(edge *scan.Edge) string {
	if edge.Label == "" {
		return "@edge " + edge.From + edge.Shape + edge.To
	}
	return "@edge " + edge.From + edge.Shape + edge.To + " " + edge.Label
}

type arcStyle uint8

const (
	arcPlain arcStyle = iota
	arcArrow
	arcBoth
	arcTee
)

func writeArcPath(paint *wavePaint, offsets *offsetList, shape string, x1, y1, x2, y2 float64, labeled bool, s *scheme.Scheme) (float64, float64, bool) {
	dx := x2 - x1
	dy := y2 - y1
	lx := (x1 + x2) / 2.0
	ly := (y1 + y2) / 2.0

	var style arcStyle
	switch shape {
	case "", "-", "~", "-~", "~-", "-|", "|-", "-|-":
		style = arcPlain
	case "->", "~>", "-~>", "~->", "-|>", "|->", "-|->":
		style = arcArrow
	case "<->", "<~->", "<|->", "<~>", "<-~>", "<-|>", "<-|->":
		style = arcBoth
	case "+":
		style = arcTee
	default:
		return 0, 0, false
	}

	body := paint.body
	body = append(body, `<path d="`...)
	switch shape {
	case "", "-", "->", "<->", "+":
		body = writeArcLine(body, x1, y1, x2, y2)
	case "~", "~>", "<~>":
		body = writeArcCurve(body, x1, y1, 0.7*dx, 0.0, 0.3*dx, dy, dx, dy)
	case "-~", "-~>", "<-~>":
		if labeled {
			lx = x1 + dx*0.75
		}
		body = writeArcCurve(body, x1, y1, 0.7*dx, 0.0, dx, dy, dx, dy)
	case "~-", "~->", "<~->":
		if labeled {
			lx = x1 + dx*0.25
		}
		body = writeArcCurve(body, x1, y1, 0.0, 0.0, 0.3*dx, dy, dx, dy)
	case "-|", "-|>", "<-|>":
		if labeled {
			lx = x2
		}
		body = writeArcOrtho(body, x1, y1, dx, 0.0, 0.0, dy)
	case "|-", "|->", "<|->":
		if labeled {
			lx = x1
		}
		body = writeArcOrtho(body, x1, y1, 0.0, dy, dx, 0.0)
	case "-|-", "-|->", "<-|->":
		body = writeArcElbow(body, x1, y1, dx, dy)
	}
	body = append(body, `" style="`...)
	paint.body = body

	switch style {
	case arcPlain:
		paint.body = append(paint.body, `fill:none;stroke:`...)
		paint.body = append(paint.body, s.Bracket...)
		paint.body = append(paint.body, `;stroke-width:1`...)
	case arcArrow:
		paint.pushURLRef(offsets, `marker-end:url(#`, `arrowhead);stroke:`)
		paint.body = append(paint.body, s.Bracket...)
		paint.body = append(paint.body, `;stroke-width:1;fill:none`...)
	case arcBoth:
		paint.pushURLRef(offsets, `marker-end:url(#`, `arrowhead);`)
		paint.pushURLRef(offsets, `marker-start:url(#`, `arrowtail);stroke:`)
		paint.body = append(paint.body, s.Bracket...)
		paint.body = append(paint.body, `;stroke-width:1;fill:none`...)
	case arcTee:
		paint.pushURLRef(offsets, `marker-end:url(#`, `tee);`)
		paint.pushURLRef(offsets, `marker-start:url(#`, `tee);fill:none;stroke:`)
		paint.body = append(paint.body, s.Bracket...)
		paint.body = append(paint.body, `;stroke-width:1`...)
	}
	paint.body = append(paint.body, `"/>`...)
	return lx, ly, true
}

func writeArcLine(body []byte, x1, y1, x2, y2 float64) []byte {
	body = append(body, 'M')
	body = svgw.AppendF64(body, x1)
	body = append(body, ',')
	body = svgw.AppendF64(body, y1)
	body = append(body, ' ')
	body = svgw.AppendF64(body, x2)
	body = append(body, ',')
	return svgw.AppendF64(body, y2)
}

func writeArcCurve(body []byte, x, y, c1x, c1y, c2x, c2y, ex, ey float64) []byte {
	body = append(body, 'M')
	body = svgw.AppendF64(body, x)
	body = append(body, ',')
	body = svgw.AppendF64(body, y)
	body = append(body, ` c `...)
	body = svgw.AppendF64(body, c1x)
	body = append(body, ',')
	body = svgw.AppendF64(body, c1y)
	body = append(body, ' ')
	body = svgw.AppendF64(body, c2x)
	body = append(body, ',')
	body = svgw.AppendF64(body, c2y)
	body = append(body, ' ')
	body = svgw.AppendF64(body, ex)
	body = append(body, ',')
	return svgw.AppendF64(body, ey)
}

func writeArcOrtho(body []byte, x, y, dx1, dy1, dx2, dy2 float64) []byte {
	body = append(body, 'm')
	body = svgw.AppendF64(body, x)
	body = append(body, ',')
	body = svgw.AppendF64(body, y)
	body = append(body, ' ')
	body = svgw.AppendF64(body, dx1)
	body = append(body, ',')
	body = svgw.AppendF64(body, dy1)
	body = append(body, ' ')
	body = svgw.AppendF64(body, dx2)
	body = append(body, ',')
	return svgw.AppendF64(body, dy2)
}

func writeArcElbow(body []byte, x, y, dx, dy float64) []byte {
	body = writeArcOrtho(body, x, y, dx/2.0, 0.0, 0.0, dy)
	body = append(body, ' ')
	body = svgw.AppendF64(body, dx/2.0)
	return append(body, `,0`...)
}

func drawArcLabel(body []byte, x, y float64, text string, font float64, s *scheme.Scheme) []byte {
	if !(font > 0.0) {
		font = 11.0
	}
	w := width.TextWidth(text, font) + 6.0
	body = append(body, `<g transform="translate(`...)
	body = svgw.AppendF64(body, x)
	body = append(body, ',')
	body = svgw.AppendF64(body, y)
	body = append(body, `)"><rect x="`...)
	body = svgw.AppendF64(body, -(w / 2.0))
	body = append(body, `" y="`...)
	body = svgw.AppendF64(body, -(font/2.0)-2.0)
	body = append(body, `" width="`...)
	body = svgw.AppendF64(body, w)
	body = append(body, `" height="`...)
	body = svgw.AppendF64(body, font+4.0)
	body = append(body, `" rx="2" fill="`...)
	body = append(body, s.Paper...)
	body = append(body, `"/><text text-anchor="middle" y="`...)
	body = svgw.AppendF64(body, math.Round(0.3*font))
	body = append(body, `" font-size="`...)
	body = svgw.AppendF64(body, font)
	body = append(body, `">`...)
	body = svgw.AppendEsc(body, text)
	return append(body, `</text></g>`...)
}

func writeCaption(body []byte, c *scan.Cap, head bool, xmax float64, gy, yTick int64, hscale int32, s *scheme.Scheme) []byte {
	if c.HasText {
		var y float64
		if head {
			if yTick != 0 {
				y = -33.0
			} else {
				y = -13.0
			}
		} else {
			if yTick != 0 {
				y = float64(gy) + 45.0
			} else {
				y = float64(gy) + 25.0
			}
		}
		body = append(body, `<text x="`...)
		body = svgw.AppendF64(body, xmax*float64(scan.XS)/2.0)
		body = append(body, `" y="`...)
		body = svgw.AppendF64(body, y)
		body = append(body, `" text-anchor="middle" font-size="14" font-weight="600" xml:space="preserve">`...)
		body = svgw.AppendEsc(body, c.Text)
		body = append(body, `</text>`...)
	}
	mstep := 2.0 * float64(hscale) * float64(scan.XS)
	ticks, tocks := tickCounts(xmax, hscale)
	y := float64(gy) + 15.0
	if head {
		y = -5.0
	}
	body = writeTicks(body, &c.Tick, 0.0, mstep, y, ticks, c.Every, s)
	body = writeTicks(body, &c.Tock, mstep/2.0, mstep, y, tocks, c.Every, s)
	return body
}

func tickCounts(xmax float64, hscale int32) (int64, int64) {
	marks := math.Max(xmax, 0.0) / (2.0 * float64(hscale))
	ticks := int64(math.Floor(marks)) + 1
	var tocks int64
	if marks >= 0.5 {
		tocks = int64(math.Floor(marks-0.5)) + 1
	}
	return ticks, tocks
}

func appendSeriesBytes(out []byte, value float64, dp int, fixed bool) []byte {
	if fixed {
		return strconv.AppendFloat(out, value, 'f', min(dp, 15), 64)
	}
	return appendTickNumber(out, value)
}

func seriesText(value float64, dp int, fixed bool) string {
	var buf [64]byte
	return string(appendSeriesBytes(buf[:0], value, dp, fixed))
}

func tickWidth(tick *scan.Tick, count int64) float64 {
	if count <= 0 {
		return 0.0
	}
	switch tick.Kind {
	case scan.TickOff:
		return 0.0
	case scan.TickSeries:
		last := tick.Offset + tick.Step*float64(count-1)
		return math.Max(
			width.TextWidth(seriesText(tick.Offset, tick.DP, tick.Fixed), 11.0),
			width.TextWidth(seriesText(last, tick.DP, tick.Fixed), 11.0),
		)
	case scan.TickLabels:
		limit := len(tick.Labels)
		if count < int64(limit) {
			limit = int(count)
		}
		maxW := 0.0
		for i := 0; i < limit; i++ {
			w := width.TextWidth(tick.Labels[i], 11.0)
			if w > maxW {
				maxW = w
			}
		}
		return maxW
	default:
		return 0.0
	}
}

func writeTicks(body []byte, tick *scan.Tick, x0, dx, y float64, count int64, every float64, s *scheme.Scheme) []byte {
	switch tick.Kind {
	case scan.TickOff:
		return body
	case scan.TickLabels:
		if int64(len(tick.Labels)) < count {
			count = int64(len(tick.Labels))
		}
	}
	if count <= 0 {
		return body
	}
	offset := 0.0
	if tick.Kind == scan.TickSeries {
		offset = tick.Offset
	}
	first, period, ok := tickFilter(offset, every)
	if !ok {
		return body
	}
	minimum := max(int64(math.Ceil((tickWidth(tick, count)+10.0)/dx)), divCeil64(count, 10_000), 1)
	// Thin the already selected tick sequence, keeping its phase.
	mult := max(divCeil64(minimum, period), 1)
	stride := satMul64(period, mult)
	opened := false
	var labelBuf [64]byte

	for i := first; i < count; {
		if every == 0.0 || modZero(float64(i)+offset, every) {
			if !opened {
				body = append(body, `<g fill="`...)
				body = append(body, s.Tick...)
				body = append(body, `" font-size="11" text-anchor="middle" xml:space="preserve">`...)
				opened = true
			}
			body = append(body, `<text x="`...)
			body = svgw.AppendF64(body, float64(i)*dx+x0)
			body = append(body, `" y="`...)
			body = svgw.AppendF64(body, y)
			body = append(body, `">`...)
			if tick.Kind == scan.TickSeries {
				lbl := appendSeriesBytes(labelBuf[:0], tick.Offset+tick.Step*float64(i), tick.DP, tick.Fixed)
				body = appendEscBytes(body, lbl)
			} else {
				body = svgw.AppendEsc(body, tick.Labels[i])
			}
			body = append(body, `</text>`...)
		}
		if stride > count-i {
			break
		}
		i += stride
	}
	if opened {
		body = append(body, `</g>`...)
	}
	return body
}

func divCeil64(a, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	return 1 + (a-1)/b
}

func satMul64(a, b int64) int64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > math.MaxInt64/b {
		return math.MaxInt64
	}
	return a * b
}

func appendEscBytes(dst, src []byte) []byte {
	// Numeric tick labels are ASCII without XML special characters in the vast majority of cases.
	for i := 0; i < len(src); i++ {
		b := src[i]
		if b < 0x20 || b == '&' || b == '<' || b == '>' || b == '"' || b == '\'' || b == 0xef {
			return svgw.AppendEsc(dst, string(src))
		}
	}
	return append(dst, src...)
}

var (
	i128Max = func() *big.Int {
		v := big.NewInt(1)
		v.Lsh(v, 127)
		return v.Sub(v, big.NewInt(1))
	}()
	i128Min = func() *big.Int {
		v := big.NewInt(1)
		v.Lsh(v, 127)
		return v.Neg(v)
	}()
	bigMaxP = func() *big.Int {
		v, _ := new(big.Int).SetString("1000000000000000000000000000000", 10)
		return v
	}()
	bigMaxQ   = big.NewInt(1_000_000_000)
	bigU64Max = new(big.Int).SetUint64(math.MaxUint64)
)

func fitsI128(v *big.Int) bool {
	return v.Cmp(i128Min) >= 0 && v.Cmp(i128Max) <= 0
}

// tickFilter returns the first integral index and repetition interval satisfying
// (index + offset) % every == 0. Fractional `every` values use exact 128-bit
// rational convergents (matching Rust's i128 tick filter without narrowing to 64-bit).
func tickFilter(offset, every float64) (int64, int64, bool) {
	if math.IsNaN(offset) || math.IsInf(offset, 0) || math.IsNaN(every) || math.IsInf(every, 0) {
		return 0, 0, false
	}
	every = math.Abs(every)
	if every <= 1e-9 {
		return 0, 1, true
	}
	if math.Trunc(every) == every {
		first := remEuclid(-offset, every)
		if !(math.Abs(first-math.Round(first)) <= 1e-9) || first > float64(math.MaxUint64) {
			return 0, 0, false
		}
		f := math.Round(first)
		var firstI64 int64
		if f >= float64(math.MaxInt64) {
			firstI64 = math.MaxInt64
		} else {
			firstI64 = int64(f)
		}
		var period int64 = 1
		if every >= float64(math.MaxInt64) {
			period = math.MaxInt64
		} else if int64(every) > 1 {
			period = int64(every)
		}
		return firstI64, period, true
	}

	p, q, ok := rationalInterval(every)
	if !ok {
		return 0, 0, false
	}
	qF64, _ := new(big.Float).SetInt(q).Float64()
	remF := remEuclid(offset, every) * qF64
	if math.IsNaN(remF) || math.IsInf(remF, 0) || !(math.Abs(remF-math.Round(remF)) <= 1e-7) {
		return 0, 0, false
	}
	remInt, _ := new(big.Float).SetFloat64(math.Round(remF)).Int(nil)
	if remInt == nil || !fitsI128(remInt) {
		return 0, 0, false
	}
	remainder := new(big.Int).Mod(remInt, p)

	k := big.NewInt(0)
	if q.Cmp(big.NewInt(1)) != 0 {
		remModQ := new(big.Int).Mod(remainder, q)
		pModQ := new(big.Int).Mod(p, q)
		inv := new(big.Int).ModInverse(pModQ, q)
		if inv == nil {
			return 0, 0, false
		}
		k.Mul(remModQ, inv)
		k.Mod(k, q)
	}

	// first = ((k * p - remainder) / q) rem_euclid p
	kp := new(big.Int).Mul(k, p)
	diff := kp.Sub(kp, remainder)
	quot := new(big.Int).Quo(diff, q)
	first := quot.Mod(quot, p)

	if first.Sign() < 0 || first.Cmp(bigU64Max) > 0 {
		return 0, 0, false
	}
	var firstI64 int64
	if first.IsInt64() {
		firstI64 = first.Int64()
	} else {
		firstI64 = math.MaxInt64
	}
	var period int64 = 1
	if p.IsInt64() {
		if pv := p.Int64(); pv > 1 {
			period = pv
		}
	} else {
		period = math.MaxInt64
	}
	return firstI64, period, true
}

func rationalInterval(value float64) (*big.Int, *big.Int, bool) {
	p0 := big.NewInt(0)
	p1 := big.NewInt(1)
	q0 := big.NewInt(1)
	q1 := big.NewInt(0)
	rest := value
	for i := 0; i < 32; i++ {
		if math.IsNaN(rest) || math.IsInf(rest, 0) || rest > 1e30 {
			return nil, nil, false
		}
		wholeF := math.Floor(rest)
		whole, _ := new(big.Float).SetFloat64(wholeF).Int(nil)
		if whole == nil || !fitsI128(whole) {
			return nil, nil, false
		}
		p := new(big.Int).Mul(whole, p1)
		p.Add(p, p0)
		if !fitsI128(p) {
			return nil, nil, false
		}
		q := new(big.Int).Mul(whole, q1)
		q.Add(q, q0)
		if !fitsI128(q) {
			return nil, nil, false
		}
		if q.Cmp(bigMaxQ) > 0 || p.Cmp(bigMaxP) > 0 {
			return nil, nil, false
		}
		if q.Sign() > 0 && p.Sign() > 0 {
			pf, _ := new(big.Float).SetInt(p).Float64()
			qf, _ := new(big.Float).SetInt(q).Float64()
			if math.Abs(pf/qf-value) < 1e-12 {
				return p, q, true
			}
		}
		p0, p1 = p1, p
		q0, q1 = q1, q
		rest = 1.0 / (rest - wholeF)
	}
	return nil, nil, false
}

func modZero(n, every float64) bool {
	if every == 0.0 {
		return true
	}
	r := math.Mod(n, every)
	return math.Abs(r) < 1e-9 || math.Abs(r-every) < 1e-9 || math.Abs(r+every) < 1e-9
}

func appendTickNumber(out []byte, v float64) []byte {
	if !math.IsNaN(v) && !math.IsInf(v, 0) && math.Trunc(v) == v && math.Abs(v) < 1.0e15 {
		return svgw.AppendI64(out, int64(math.Round(v)))
	}
	return strconv.AppendFloat(out, v, 'f', -1, 64)
}

func writeGroups(body []byte, doc *Doc, yhead int64, s *scheme.Scheme) []byte {
	body = append(body, `<g>`...)
	for i := range doc.Groups {
		g := &doc.Groups[i]
		if g.Height <= 0 {
			continue
		}
		x := float64(g.X) + 0.5
		y := float64(g.Y)*float64(scan.YO) + 3.5 + float64(yhead)
		h := float64(g.Height)*float64(scan.YO) - 16.0
		body = append(body, `<path fill="none" stroke="`...)
		body = append(body, s.Bracket...)
		body = append(body, `" stroke-width="1" d="M`...)
		body = svgw.AppendF64(body, x)
		body = append(body, ',')
		body = svgw.AppendF64(body, y)
		body = append(body, ` c -3,0 -5,2 -5,5 l 0,`...)
		body = svgw.AppendF64(body, h)
		body = append(body, ` c 0,3 2,5 5,5"/>`...)
		if g.HasName {
			tx := float64(g.X) - 10.0
			ty := float64(scan.YO)*(float64(g.Y)+float64(g.Height)/2.0) + float64(yhead)
			body = append(body, `<g transform="translate(`...)
			body = svgw.AppendF64(body, tx)
			body = append(body, ',')
			body = svgw.AppendF64(body, ty)
			body = append(body, `) rotate(270)"><text text-anchor="middle" fill="`...)
			body = append(body, s.Muted...)
			body = append(body, `" xml:space="preserve"`...)
			room := math.Max(float64(g.Height)*float64(scan.YO)-12.0, 1.0)
			if width.TextWidth(g.Name, 12.0) > room {
				body = append(body, ` textLength="`...)
				body = svgw.AppendF64(body, room)
				body = append(body, `" lengthAdjust="spacingAndGlyphs"`...)
			}
			body = append(body, '>')
			body = svgw.AppendEsc(body, g.Name)
			body = append(body, `</text></g>`...)
		}
	}
	return append(body, `</g>`...)
}

func isAlreadyLower(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x80 {
			if b >= 'A' && b <= 'Z' {
				return false
			}
		} else {
			return s == strings.ToLower(s)
		}
	}
	return true
}

func drawGapString(body []byte, gaps string, nlanes int64, hscale int32, xmin int64, plotWidth float64, s *scheme.Scheme) []byte {
	if nlanes <= 0 || plotWidth <= 0.0 {
		return body
	}
	scale := float64(hscale) * float64(scan.XS) * 2.0
	height := nlanes * scan.YO
	pos := 0
	n := len(gaps)
	for i := 0; ; i++ {
		for pos < n {
			b := gaps[pos]
			if b < 0x80 {
				if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v' {
					pos++
					continue
				}
				break
			}
			r, w := utf8.DecodeRuneInString(gaps[pos:])
			if !unicode.IsSpace(r) {
				break
			}
			pos += w
		}
		if pos >= n {
			break
		}
		start := pos
		for pos < n {
			b := gaps[pos]
			if b < 0x80 {
				if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v' {
					break
				}
				pos++
				continue
			}
			r, w := utf8.DecodeRuneInString(gaps[pos:])
			if unicode.IsSpace(r) {
				break
			}
			pos += w
		}
		c := gaps[start:pos]
		if c == "." {
			continue
		}
		offset := 0.0
		if isAlreadyLower(c) {
			offset = 0.5
		}
		x := scale*(float64(i)+offset) - float64(xmin)*float64(scan.XS)
		if x < -6.0 {
			continue
		}
		if x > plotWidth+6.0 {
			break
		}
		body = append(body, `<g transform="translate(`...)
		body = svgw.AppendF64(body, x)
		body = append(body, `)">`...)
		switch c {
		case "1", "|":
			body = gapBackdrop(body, 4.0, height, s)
			body = gapVLine(body, 0.0, height, s)
		case "2":
			body = gapBackdrop(body, 4.0, height, s)
			body = gapVLine(body, -2.0, height, s)
			body = gapVLine(body, 2.0, height, s)
		case "3":
			body = gapBackdrop(body, 6.0, height, s)
			body = gapVLine(body, -3.0, height, s)
			body = gapVLine(body, 0.0, height, s)
			body = gapVLine(body, 3.0, height, s)
		case "[":
			body = gapBackdrop(body, 4.0, height, s)
			body = append(body, `<path fill="none" stroke="`...)
			body = append(body, s.Ink...)
			body = append(body, `" d="M2,0 h-4 v`...)
			body = svgw.AppendI64(body, height-1)
			body = append(body, ` h4"/>`...)
		case "]":
			body = gapBackdrop(body, 4.0, height, s)
			body = append(body, `<path fill="none" stroke="`...)
			body = append(body, s.Ink...)
			body = append(body, `" d="M-2,0 h4 v`...)
			body = svgw.AppendI64(body, height-1)
			body = append(body, ` h-4"/>`...)
		case "(":
			body = gapBackdrop(body, 4.0, height, s)
			body = append(body, `<path fill="none" stroke="`...)
			body = append(body, s.Ink...)
			body = append(body, `" d="M2,0 a4,4 0 0 0 -4,4 v`...)
			body = svgw.AppendI64(body, height-9)
			body = append(body, ` a4,4 0 0 0 4,4"/>`...)
		case ")":
			body = gapBackdrop(body, 4.0, height, s)
			body = append(body, `<path fill="none" stroke="`...)
			body = append(body, s.Ink...)
			body = append(body, `" d="M-2,0 a4,4 0 0 1 4,4 v`...)
			body = svgw.AppendI64(body, height-9)
			body = append(body, ` a4,4 0 0 1 -4,4"/>`...)
		default:
			body = gapBackdrop(body, 4.0, height, s)
		}
		body = append(body, `</g>`...)
	}
	return body
}

func gapBackdrop(body []byte, w float64, h int64, s *scheme.Scheme) []byte {
	body = append(body, `<rect x="`...)
	body = svgw.AppendF64(body, -w/2.0)
	body = append(body, `" width="`...)
	body = svgw.AppendF64(body, w)
	body = append(body, `" height="`...)
	body = svgw.AppendI64(body, h)
	body = append(body, `" fill="`...)
	body = append(body, s.Paper...)
	return append(body, `" fill-opacity="0.9" stroke="none"/>`...)
}

func gapVLine(body []byte, x float64, h int64, s *scheme.Scheme) []byte {
	body = append(body, `<line x1="`...)
	body = svgw.AppendF64(body, x)
	body = append(body, `" x2="`...)
	body = svgw.AppendF64(body, x)
	body = append(body, `" y1="0" y2="`...)
	body = svgw.AppendI64(body, h)
	body = append(body, `" stroke="`...)
	body = append(body, s.Ink...)
	return append(body, `" stroke-width="1"/>`...)
}
