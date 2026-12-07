package wave

import (
	"strings"

	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
	"github.com/eaSyMaxSU/TheGreatWave/internal/svgw"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

type clockKey struct {
	s0    code
	s1    code
	s2    code
	s3    code
	extra int64
}

type wavePaint struct {
	body           []byte
	urlOffsets     []int
	clocks         []clockKey
	hatch          bool
	scheme         *scheme.Scheme
	pending        []byte
	hasPendingDash bool
	pendingDash    bool
}

func newWavePaint(s *scheme.Scheme, bodyCap int) wavePaint {
	return wavePaint{
		body:       make([]byte, 0, bodyCap),
		urlOffsets: make([]int, 0, 8),
		scheme:     s,
		pending:    make([]byte, 0, 128),
	}
}

func (p *wavePaint) pushURLRef(prefix, id string) {
	p.body = append(p.body, prefix...)
	p.urlOffsets = append(p.urlOffsets, len(p.body))
	p.body = append(p.body, id...)
}

func (p *wavePaint) flushPending() {
	if !p.hasPendingDash {
		return
	}
	dash := p.pendingDash
	p.hasPendingDash = false
	if len(p.pending) == 0 {
		return
	}
	p.body = append(p.body, `<path d="`...)
	p.body = append(p.body, p.pending...)
	p.pending = p.pending[:0]
	p.body = append(p.body, '"')
	if dash {
		p.body = append(p.body, ` stroke-dasharray="1,3"`...)
	}
	p.body = append(p.body, `/>`...)
}

func (p *wavePaint) startStroke(dash bool) {
	if !p.hasPendingDash || p.pendingDash != dash {
		p.flushPending()
		p.hasPendingDash = true
		p.pendingDash = dash
	}
}

func paintWave(paint *wavePaint, pats []pat, skip, end int64) {
	if end <= skip {
		return
	}
	paint.body = append(paint.body, `<g fill="none" stroke="`...)
	paint.body = append(paint.body, paint.scheme.Ink...)
	paint.body = append(paint.body, `" stroke-width="1" stroke-linecap="round" stroke-linejoin="round">`...)

	for i := range pats {
		p := &pats[i]
		if p.at >= end {
			break
		}
		switch p.kind {
		case patFill:
			lo := max(p.at, skip)
			hi := min(p.at+p.extra, end)
			if lo >= hi {
				continue
			}
			drawSpan(paint, p.s0, (lo-skip)*scan.XS, (hi-lo)*scan.XS)
		case patLead:
			if p.at >= skip {
				drawOne(paint, p.s0, (p.at-skip)*scan.XS)
			}
			if p.extra > 0 {
				start := p.at + 1
				lo := max(start, skip)
				hi := min(start+p.extra, end)
				if lo < hi {
					drawSpan(paint, p.s1, (lo-skip)*scan.XS, (hi-lo)*scan.XS)
				}
			}
		case patClock:
			drawClock(paint, p.at, p.s0, p.s1, p.s2, p.s3, p.extra, p.times, skip, end)
		}
	}

	paint.flushPending()
	paint.body = append(paint.body, `</g>`...)
}

func drawClock(paint *wavePaint, at int64, s0, s1, s2, s3 code, extra, times, skip, end int64) {
	period := 2 * (extra + 1)
	total := times * period
	hi := min(at+total, end)
	lo := max(at, skip)
	if lo >= hi || total <= 0 {
		return
	}
	key := clockKey{s0: s0, s1: s1, s2: s2, s3: s3, extra: extra}
	id := -1
	for i := range paint.clocks {
		if paint.clocks[i] == key {
			id = i
			break
		}
	}
	if id < 0 {
		id = len(paint.clocks)
		paint.clocks = append(paint.clocks, key)
	}
	xStart := (at - skip) * scan.XS
	xEnd := (hi - skip) * scan.XS

	const pad int64 = 4
	if at >= skip {
		clockEdge(paint, s0, xStart, xStart+pad)
	}
	left := max(xStart+pad, 0)
	complete := at+total <= end
	right := xEnd
	if complete {
		right = xEnd - pad
	}
	var origin int64
	if at < skip {
		origin = -((skip - at) % period) * scan.XS
	} else {
		origin = xStart
	}
	paint.flushPending()
	paint.body = append(paint.body, `<g transform="translate(`...)
	paint.body = svgw.AppendI64(paint.body, origin)
	paint.body = append(paint.body, `)"><rect x="`...)
	paint.body = svgw.AppendI64(paint.body, left-origin)
	paint.body = append(paint.body, `" y="-2" width="`...)
	paint.body = svgw.AppendI64(paint.body, right-left)
	paint.body = append(paint.body, `" height="`...)
	paint.body = svgw.AppendI64(paint.body, scan.YS+4)
	paint.body = append(paint.body, `" fill="url(#`...)
	paint.urlOffsets = append(paint.urlOffsets, len(paint.body))
	paint.body = append(paint.body, 'k')
	paint.body = svgw.AppendI64(paint.body, int64(id))
	paint.body = append(paint.body, `)" stroke="none"/></g>`...)
	if complete {
		drawSpan(paint, s3, right, pad)
	}
}

func drawSpan(paint *wavePaint, c code, x, w int64) {
	if w <= 0 {
		return
	}
	switch c.kind {
	case codeHigh, codeDashH:
		hline(paint, x, w, 0, c.kind == codeDashH)
	case codeLow, codeDashL:
		hline(paint, x, w, scan.YS, c.kind == codeDashL)
	case codeMid:
		hline(paint, x, w, scan.YS/2, false)
	case codeX:
		paint.hatch = true
		drawRect(paint, x, 0, w, scan.YS, "url(#xh)")
		rails(paint, x, w)
	case codeBus:
		fill := paint.scheme.Bus(c.a)
		drawRect(paint, x, 0, w, scan.YS, fill)
		rails(paint, x, w)
	default:
		drawOne(paint, c, x)
	}
}

func drawOne(paint *wavePaint, c code, x int64) {
	switch c.kind {
	case codeRise:
		clockEdge(paint, code{kind: codeRise}, x, x+scan.XS)
	case codeFall:
		clockEdge(paint, code{kind: codeFall}, x, x+scan.XS)
	case codeRiseA:
		clockEdge(paint, code{kind: codeRiseA}, x, x+scan.XS)
	case codeFallA:
		clockEdge(paint, code{kind: codeFallA}, x, x+scan.XS)
	case codeSoft:
		drawSoft(paint, c.a, c.b, x)
	default:
		drawSpan(paint, c, x, scan.XS)
	}
}

type endKindType uint8

const (
	endLine endKindType = iota
	endX
	endBus
)

type endSpec struct {
	kind endKindType
	y    int64
	dash bool
	bus  byte
}

func getEndKind(c byte) endSpec {
	switch c {
	case '0', 'l', 'L', 'p', 'P':
		return endSpec{kind: endLine, y: scan.YS}
	case 'd':
		return endSpec{kind: endLine, y: scan.YS, dash: true}
	case '1', 'h', 'H', 'n', 'N':
		return endSpec{kind: endLine, y: 0}
	case 'u':
		return endSpec{kind: endLine, y: 0, dash: true}
	case 'z':
		return endSpec{kind: endLine, y: scan.YS / 2}
	case 'x':
		return endSpec{kind: endX}
	case '=', '2':
		return endSpec{kind: endBus, bus: 2}
	default:
		if c >= '3' && c <= '9' {
			return endSpec{kind: endBus, bus: c - '0'}
		}
		return endSpec{kind: endX}
	}
}

func drawSoft(paint *wavePaint, prev, next byte, x int64) {
	a := getEndKind(prev)
	b := getEndKind(next)
	s := paint.scheme
	switch {
	case a.kind == endBus && b.kind == endBus:
		bandBand(paint, x, s.Bus(a.bus), s.Bus(b.bus))
	case a.kind == endLine && b.kind == endBus:
		lineBand(paint, x, a.y, a.dash, s.Bus(b.bus))
	case a.kind == endBus && b.kind == endLine:
		bandLine(paint, x, s.Bus(a.bus), b.y, b.dash)
	case a.kind == endX && b.kind == endBus:
		paint.hatch = true
		bandBand(paint, x, "url(#xh)", s.Bus(b.bus))
	case a.kind == endBus && b.kind == endX:
		paint.hatch = true
		bandBand(paint, x, s.Bus(a.bus), "url(#xh)")
	case a.kind == endX && b.kind == endX:
		drawSpan(paint, code{kind: codeX}, x, scan.XS)
	case a.kind == endX && b.kind == endLine:
		paint.hatch = true
		bandLine(paint, x, "url(#xh)", b.y, b.dash)
	case a.kind == endLine && b.kind == endX:
		paint.hatch = true
		lineBand(paint, x, a.y, a.dash, "url(#xh)")
	default:
		if a.y == b.y {
			hline(paint, x, scan.XS, a.y, a.dash || b.dash)
		} else {
			slope(paint, x, a.y, b.y, a.dash || b.dash)
		}
	}
}

func bandBand(paint *wavePaint, x int64, fill1, fill2 string) {
	paint.flushPending()
	var buf0, buf3, buf6, buf9, buf20 [24]byte
	sx0 := svgw.AppendI64(buf0[:0], x)
	sx3 := svgw.AppendI64(buf3[:0], x+3)
	sx6 := svgw.AppendI64(buf6[:0], x+6)
	sx9 := svgw.AppendI64(buf9[:0], x+9)
	sx20 := svgw.AppendI64(buf20[:0], x+scan.XS)

	body := paint.body
	body = append(body, `<path d="M`...)
	body = append(body, sx0...)
	body = append(body, ` 0L`...)
	body = append(body, sx3...)
	body = append(body, ` 0L`...)
	body = append(body, sx6...)
	body = append(body, ` 10L`...)
	body = append(body, sx3...)
	body = append(body, ` 20L`...)
	body = append(body, sx0...)
	body = append(body, ` 20`...)
	body = closeFillTracked(body, &paint.urlOffsets, fill1)

	body = append(body, `<path d="M`...)
	body = append(body, sx20...)
	body = append(body, ` 0L`...)
	body = append(body, sx9...)
	body = append(body, ` 0L`...)
	body = append(body, sx6...)
	body = append(body, ` 10L`...)
	body = append(body, sx9...)
	body = append(body, ` 20L`...)
	body = append(body, sx20...)
	body = append(body, ` 20`...)
	body = closeFillTracked(body, &paint.urlOffsets, fill2)
	paint.body = body

	paint.startStroke(false)
	p := paint.pending
	p = append(p, 'M')
	p = append(p, sx0...)
	p = append(p, ` 0L`...)
	p = append(p, sx3...)
	p = append(p, ` 0L`...)
	p = append(p, sx9...)
	p = append(p, ` 20L`...)
	p = append(p, sx20...)
	p = append(p, ` 20M`...)
	p = append(p, sx0...)
	p = append(p, ` 20L`...)
	p = append(p, sx3...)
	p = append(p, ` 20L`...)
	p = append(p, sx9...)
	p = append(p, ` 0L`...)
	p = append(p, sx20...)
	p = append(p, ` 0`...)
	paint.pending = p
}

func lineBand(paint *wavePaint, x, y int64, dash bool, fill string) {
	paint.flushPending()
	body := paint.body
	body = append(body, `<path d="`...)
	body = cmdM(body, x+3, y)
	body = cmdL(body, x+9, 0)
	body = cmdL(body, x+scan.XS, 0)
	body = cmdL(body, x+scan.XS, scan.YS)
	body = cmdL(body, x+9, scan.YS)
	body = append(body, 'Z')
	paint.body = closeFillTracked(body, &paint.urlOffsets, fill)

	hline(paint, x, 3, y, dash)

	paint.startStroke(false)
	p := paint.pending
	p = cmdM(p, x+scan.XS, 0)
	p = cmdL(p, x+9, 0)
	p = cmdL(p, x+3, y)
	p = cmdL(p, x+9, scan.YS)
	p = cmdH(p, x+scan.XS)
	paint.pending = p
}

func bandLine(paint *wavePaint, x int64, fill string, y int64, dash bool) {
	paint.flushPending()
	body := paint.body
	body = append(body, `<path d="`...)
	body = cmdM(body, x, 0)
	body = cmdL(body, x+3, 0)
	body = cmdL(body, x+9, y)
	body = cmdL(body, x+3, scan.YS)
	body = cmdL(body, x, scan.YS)
	body = append(body, 'Z')
	paint.body = closeFillTracked(body, &paint.urlOffsets, fill)

	paint.startStroke(false)
	p := paint.pending
	p = cmdM(p, x, 0)
	p = cmdL(p, x+3, 0)
	p = cmdL(p, x+9, y)
	p = cmdL(p, x+3, scan.YS)
	p = cmdH(p, x)
	paint.pending = p

	hline(paint, x+9, scan.XS-9, y, dash)
}

func slope(paint *wavePaint, x, y1, y2 int64, dash bool) {
	paint.startStroke(dash)
	p := paint.pending
	p = cmdM(p, x, y1)
	p = cmdL(p, x+3, y1)
	p = cmdL(p, x+9, y2)
	p = cmdH(p, x+scan.XS)
	paint.pending = p
}

func hline(paint *wavePaint, x, w, y int64, dash bool) {
	paint.startStroke(dash)
	p := paint.pending
	p = cmdM(p, x, y)
	p = cmdH(p, x+w)
	paint.pending = p
}

func rails(paint *wavePaint, x, w int64) {
	var bx, bxw [24]byte
	sx := svgw.AppendI64(bx[:0], x)
	sxw := svgw.AppendI64(bxw[:0], x+w)
	paint.startStroke(false)
	p := paint.pending
	p = append(p, 'M')
	p = append(p, sx...)
	p = append(p, ` 0H`...)
	p = append(p, sxw...)
	p = append(p, 'M')
	p = append(p, sx...)
	p = append(p, ` 20H`...)
	p = append(p, sxw...)
	paint.pending = p
}

func arrowAt(body []byte, x int64, rise bool, ink string) []byte {
	body = append(body, `<path d="`...)
	if rise {
		body = cmdM(body, x-3, 12)
		body = cmdL(body, x, 3)
		body = cmdL(body, x+3, 12)
		body = append(body, 'Z')
	} else {
		body = cmdM(body, x-3, 8)
		body = cmdL(body, x, 17)
		body = cmdL(body, x+3, 8)
		body = append(body, 'Z')
	}
	body = append(body, `" fill="`...)
	body = append(body, ink...)
	return append(body, `" stroke="none"/>`...)
}

func writeClockPattern(body []byte, id int, key clockKey, ink string) []byte {
	half := (key.extra + 1) * scan.XS
	full := half * 2
	body = append(body, `<pattern id="k`...)
	body = svgw.AppendI64(body, int64(id))
	body = append(body, `" x="-4" y="-2" width="`...)
	body = svgw.AppendI64(body, full)
	body = append(body, `" height="`...)
	body = svgw.AppendI64(body, scan.YS+4)
	body = append(body, `" patternUnits="userSpaceOnUse" fill="none" stroke="`...)
	body = append(body, ink...)
	body = append(body, `" stroke-width="1" stroke-linecap="round" stroke-linejoin="round" viewBox="-4 -2 `...)
	body = svgw.AppendI64(body, full)
	body = append(body, ' ')
	body = svgw.AppendI64(body, scan.YS+4)
	body = append(body, `"><path d="`...)
	body = edgeD(body, key.s3, -4, 0)
	body = edgeD(body, key.s0, 0, half)
	body = edgeD(body, key.s2, half, full-4)
	body = append(body, `"/>`...)
	if key.s0.kind == codeRiseA {
		body = arrowAt(body, 0, true, ink)
	}
	if key.s0.kind == codeFallA {
		body = arrowAt(body, 0, false, ink)
	}
	if key.s2.kind == codeRiseA {
		body = arrowAt(body, half, true, ink)
	}
	if key.s2.kind == codeFallA {
		body = arrowAt(body, half, false, ink)
	}
	return append(body, `</pattern>`...)
}

func clockEdge(paint *wavePaint, c code, x0, x1 int64) {
	dash := c.kind == codeDashH || c.kind == codeDashL
	paint.startStroke(dash)
	paint.pending = edgeD(paint.pending, c, x0, x1)
	if c.kind == codeRiseA || c.kind == codeFallA {
		paint.flushPending()
		paint.body = arrowAt(paint.body, x0, c.kind == codeRiseA, paint.scheme.Ink)
	}
}

func edgeD(body []byte, c code, x0, x1 int64) []byte {
	switch c.kind {
	case codeRise, codeRiseA:
		body = cmdM(body, x0, scan.YS)
		body = cmdV(body, 0)
		return cmdH(body, x1)
	case codeFall, codeFallA:
		body = cmdM(body, x0, 0)
		body = cmdV(body, scan.YS)
		return cmdH(body, x1)
	case codeLow, codeDashL:
		body = cmdM(body, x0, scan.YS)
		return cmdH(body, x1)
	case codeMid:
		body = cmdM(body, x0, scan.YS/2)
		return cmdH(body, x1)
	default:
		body = cmdM(body, x0, 0)
		return cmdH(body, x1)
	}
}

func drawRect(paint *wavePaint, x, y, w, h int64, fill string) {
	paint.flushPending()
	body := paint.body
	body = append(body, `<rect x="`...)
	body = svgw.AppendI64(body, x)
	if y == 0 && h == 20 {
		body = append(body, `" y="0" width="`...)
		body = svgw.AppendI64(body, w)
		body = append(body, `" height="20" fill="`...)
	} else {
		body = append(body, `" y="`...)
		body = svgw.AppendI64(body, y)
		body = append(body, `" width="`...)
		body = svgw.AppendI64(body, w)
		body = append(body, `" height="`...)
		body = svgw.AppendI64(body, h)
		body = append(body, `" fill="`...)
	}
	if rest, ok := strings.CutPrefix(fill, "url(#"); ok {
		body = append(body, `url(#`...)
		paint.urlOffsets = append(paint.urlOffsets, len(body))
		body = append(body, rest...)
	} else {
		body = append(body, fill...)
	}
	paint.body = append(body, `" stroke="none"/>`...)
}

func closeFillTracked(body []byte, urlOffsets *[]int, fill string) []byte {
	body = append(body, `" fill="`...)
	if rest, ok := strings.CutPrefix(fill, "url(#"); ok {
		body = append(body, `url(#`...)
		*urlOffsets = append(*urlOffsets, len(body))
		body = append(body, rest...)
	} else {
		body = append(body, fill...)
	}
	return append(body, `" stroke="none"/>`...)
}

func cmdM(body []byte, x, y int64) []byte {
	body = append(body, 'M')
	body = svgw.AppendI64(body, x)
	body = append(body, ' ')
	return svgw.AppendI64(body, y)
}

func cmdL(body []byte, x, y int64) []byte {
	body = append(body, 'L')
	body = svgw.AppendI64(body, x)
	body = append(body, ' ')
	return svgw.AppendI64(body, y)
}

func cmdH(body []byte, x int64) []byte {
	body = append(body, 'H')
	return svgw.AppendI64(body, x)
}

func cmdV(body []byte, y int64) []byte {
	body = append(body, 'V')
	return svgw.AppendI64(body, y)
}
