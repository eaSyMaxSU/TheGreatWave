package wave

import (
	"slices"
	"strings"

	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
	"github.com/eaSyMaxSU/TheGreatWave/internal/svgw"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

const decDigits = "0001020304050607080910111213141516171819" +
	"2021222324252627282930313233343536373839" +
	"4041424344454647484950515253545556575859" +
	"6061626364656667686970717273747576777879" +
	"8081828384858687888990919293949596979899"

func fmtU64(buf *[24]byte, v uint64) []byte {
	i := len(buf)
	for v >= 100 {
		d := (v % 100) * 2
		v /= 100
		i -= 2
		buf[i] = decDigits[d]
		buf[i+1] = decDigits[d+1]
	}
	if v < 10 {
		i--
		buf[i] = '0' + byte(v)
	} else {
		d := v * 2
		i -= 2
		buf[i] = decDigits[d]
		buf[i+1] = decDigits[d+1]
	}
	return buf[i:]
}

func fmtI64(buf *[24]byte, n int64) []byte {
	var v uint64
	if n < 0 {
		v = uint64(-n)
	} else {
		v = uint64(n)
	}
	i := len(buf)
	for v >= 100 {
		d := (v % 100) * 2
		v /= 100
		i -= 2
		buf[i] = decDigits[d]
		buf[i+1] = decDigits[d+1]
	}
	if v < 10 {
		i--
		buf[i] = '0' + byte(v)
	} else {
		d := v * 2
		i -= 2
		buf[i] = decDigits[d]
		buf[i+1] = decDigits[d+1]
	}
	if n < 0 {
		i--
		buf[i] = '-'
	}
	return buf[i:]
}

type offsetList struct {
	fixed [64]int
	n     int
	extra []int
}

func (o *offsetList) push(v int) {
	if o.extra != nil {
		o.extra = append(o.extra, v)
		return
	}
	if o.n < len(o.fixed) {
		o.fixed[o.n] = v
		o.n++
		return
	}
	o.grow(v)
}

func (o *offsetList) grow(v int) {
	s := make([]int, o.n+1, len(o.fixed)*2)
	copy(s, o.fixed[:o.n])
	s[o.n] = v
	o.extra = s
}

func (o *offsetList) slice() []int {
	if o.extra != nil {
		return o.extra
	}
	return o.fixed[:o.n]
}

type clockKey struct {
	s0    code
	s1    code
	s2    code
	s3    code
	extra int64
}

type wavePaint struct {
	body           []byte
	clocks         []clockKey
	hatch          bool
	scheme         *scheme.Scheme
	hasPendingDash bool
	pendingDash    bool
}

func (p *wavePaint) pushURLRef(offsets *offsetList, prefix, id string) {
	p.body = append(p.body, prefix...)
	offsets.push(len(p.body))
	p.body = append(p.body, id...)
}

func (p *wavePaint) flushPending() {
	if !p.hasPendingDash {
		return
	}
	p.hasPendingDash = false
	p.body = append(p.body, '"')
	if p.pendingDash {
		p.body = append(p.body, ` stroke-dasharray="1,3"`...)
	}
	p.body = append(p.body, `/>`...)
}

func (p *wavePaint) startStroke(dash bool) {
	if p.hasPendingDash && p.pendingDash == dash {
		return
	}
	p.flushPending()
	p.hasPendingDash = true
	p.pendingDash = dash
	p.body = append(p.body, `<path d="`...)
}

func paintWave(paint *wavePaint, offsets *offsetList, pats []pat, skip, end int64) {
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
			drawSpan(paint, offsets, p.s0, (lo-skip)*scan.XS, (hi-lo)*scan.XS)
		case patLead:
			if p.at >= skip {
				drawOne(paint, offsets, p.s0, (p.at-skip)*scan.XS)
			}
			if p.extra > 0 {
				start := p.at + 1
				lo := max(start, skip)
				hi := min(start+p.extra, end)
				if lo < hi {
					drawSpan(paint, offsets, p.s1, (lo-skip)*scan.XS, (hi-lo)*scan.XS)
				}
			}
		case patClock:
			drawClock(paint, offsets, p.at, p.s0, p.s1, p.s2, p.s3, p.extra, p.times, skip, end)
		}
	}

	paint.flushPending()
	paint.body = append(paint.body, `</g>`...)
}

func drawClock(paint *wavePaint, offsets *offsetList, at int64, s0, s1, s2, s3 code, extra, times, skip, end int64) {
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
	offsets.push(len(paint.body))
	paint.body = append(paint.body, 'k')
	paint.body = svgw.AppendI64(paint.body, int64(id))
	paint.body = append(paint.body, `)" stroke="none"/></g>`...)
	if complete {
		drawSpan(paint, offsets, s3, right, pad)
	}
}

func drawSpan(paint *wavePaint, offsets *offsetList, c code, x, w int64) {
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
		drawRect(paint, offsets, x, 0, w, scan.YS, "url(#xh)")
		rails(paint, x, w)
	case codeBus:
		drawBusSpan(paint, offsets, x, w, paint.scheme.Bus(c.a))
	default:
		drawOne(paint, offsets, c, x)
	}
}

// putShort copies a short byte slice (typically 1-8 bytes) inline without
// invoking runtime.memmove.
func putShort(dst []byte, n int, s []byte) int {
	for i := 0; i < len(s); i++ {
		dst[n+i] = s[i]
	}
	return n + len(s)
}

func putShortStr(dst []byte, n int, s string) int {
	for i := 0; i < len(s); i++ {
		dst[n+i] = s[i]
	}
	return n + len(s)
}

func drawBusSpan(paint *wavePaint, offsets *offsetList, x, w int64, fill string) {
	paint.flushPending()
	var bx, bw, bxw [24]byte
	sx := fmtI64(&bx, x)
	var sw []byte
	if w == scan.XS {
		bw[0], bw[1] = '2', '0'
		sw = bw[:2]
	} else {
		sw = fmtI64(&bw, w)
	}
	sxw := fmtI64(&bxw, x+w)

	need := 120 + len(fill) + len(sx)*3 + len(sw) + len(sxw)*2
	body := slices.Grow(paint.body, need)
	base := len(body)
	dst := body[base:cap(body)]
	n := 0

	n += copy(dst[n:], `<rect x="`)
	n = putShort(dst, n, sx)
	n += copy(dst[n:], `" y="0" width="`)
	n = putShort(dst, n, sw)
	n += copy(dst[n:], `" height="20" fill="`)
	if len(fill) >= 5 && fill[0] == 'u' && strings.HasPrefix(fill, "url(#") {
		n += copy(dst[n:], `url(#`)
		offsets.push(base + n)
		n += copy(dst[n:], fill[5:])
	} else {
		n = putShortStr(dst, n, fill)
	}
	n += copy(dst[n:], `" stroke="none"/><path d="M`)
	n = putShort(dst, n, sx)
	dst[n], dst[n+1], dst[n+2] = ' ', '0', 'H'
	n += 3
	n = putShort(dst, n, sxw)
	dst[n] = 'M'
	n++
	n = putShort(dst, n, sx)
	dst[n], dst[n+1], dst[n+2], dst[n+3] = ' ', '2', '0', 'H'
	n += 4
	n = putShort(dst, n, sxw)

	paint.body = body[:base+n]
	paint.hasPendingDash = true
	paint.pendingDash = false
}

func drawOne(paint *wavePaint, offsets *offsetList, c code, x int64) {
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
		drawSoft(paint, offsets, c.a, c.b, x)
	default:
		drawSpan(paint, offsets, c, x, scan.XS)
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

func drawSoft(paint *wavePaint, offsets *offsetList, prev, next byte, x int64) {
	a := getEndKind(prev)
	b := getEndKind(next)
	s := paint.scheme
	switch {
	case a.kind == endBus && b.kind == endBus:
		bandBand(paint, offsets, x, s.Bus(a.bus), s.Bus(b.bus))
	case a.kind == endLine && b.kind == endBus:
		lineBand(paint, offsets, x, a.y, a.dash, s.Bus(b.bus))
	case a.kind == endBus && b.kind == endLine:
		bandLine(paint, offsets, x, s.Bus(a.bus), b.y, b.dash)
	case a.kind == endX && b.kind == endBus:
		paint.hatch = true
		bandBand(paint, offsets, x, "url(#xh)", s.Bus(b.bus))
	case a.kind == endBus && b.kind == endX:
		paint.hatch = true
		bandBand(paint, offsets, x, s.Bus(a.bus), "url(#xh)")
	case a.kind == endX && b.kind == endX:
		drawSpan(paint, offsets, code{kind: codeX}, x, scan.XS)
	case a.kind == endX && b.kind == endLine:
		paint.hatch = true
		bandLine(paint, offsets, x, "url(#xh)", b.y, b.dash)
	case a.kind == endLine && b.kind == endX:
		paint.hatch = true
		lineBand(paint, offsets, x, a.y, a.dash, "url(#xh)")
	default:
		if a.y == b.y {
			hline(paint, x, scan.XS, a.y, a.dash || b.dash)
		} else {
			slope(paint, x, a.y, b.y, a.dash || b.dash)
		}
	}
}

func bandBand(paint *wavePaint, offsets *offsetList, x int64, fill1, fill2 string) {
	paint.flushPending()
	if x > 0 && x%10 == 0 {
		// Common brick-aligned fast path: format x/10 and x/10+2 once and
		// append final digits ('0', '3', '6', '9') directly into dst without
		// extra intermediate buffers or runtime.memmove calls.
		var bp, bp2 [24]byte
		ux := uint64(x / 10)
		p := fmtU64(&bp, ux)
		p2 := fmtU64(&bp2, ux+2)

		need := 220 + len(fill1) + len(fill2) + len(p)*14 + len(p2)*4
		body := slices.Grow(paint.body, need)
		base := len(body)
		dst := body[base:cap(body)]
		n := 0

		n += copy(dst[n:], `<path d="M`)
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3] = '0', ' ', '0', 'L'
		n += 4
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3] = '3', ' ', '0', 'L'
		n += 4
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3], dst[n+4] = '6', ' ', '1', '0', 'L'
		n += 5
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3], dst[n+4] = '3', ' ', '2', '0', 'L'
		n += 5
		n = putShort(dst, n, p)
		n += copy(dst[n:], `0 20" fill="`)
		if len(fill1) >= 5 && fill1[0] == 'u' && strings.HasPrefix(fill1, "url(#") {
			n += copy(dst[n:], `url(#`)
			offsets.push(base + n)
			n += copy(dst[n:], fill1[5:])
		} else {
			n = putShortStr(dst, n, fill1)
		}
		n += copy(dst[n:], `" stroke="none"/><path d="M`)
		n = putShort(dst, n, p2)
		dst[n], dst[n+1], dst[n+2], dst[n+3] = '0', ' ', '0', 'L'
		n += 4
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3] = '9', ' ', '0', 'L'
		n += 4
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3], dst[n+4] = '6', ' ', '1', '0', 'L'
		n += 5
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3], dst[n+4] = '9', ' ', '2', '0', 'L'
		n += 5
		n = putShort(dst, n, p2)
		n += copy(dst[n:], `0 20" fill="`)
		if len(fill2) >= 5 && fill2[0] == 'u' && strings.HasPrefix(fill2, "url(#") {
			n += copy(dst[n:], `url(#`)
			offsets.push(base + n)
			n += copy(dst[n:], fill2[5:])
		} else {
			n = putShortStr(dst, n, fill2)
		}
		n += copy(dst[n:], `" stroke="none"/><path d="M`)
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3] = '0', ' ', '0', 'L'
		n += 4
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3] = '3', ' ', '0', 'L'
		n += 4
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3], dst[n+4] = '9', ' ', '2', '0', 'L'
		n += 5
		n = putShort(dst, n, p2)
		dst[n], dst[n+1], dst[n+2], dst[n+3], dst[n+4] = '0', ' ', '2', '0', 'M'
		n += 5
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3], dst[n+4] = '0', ' ', '2', '0', 'L'
		n += 5
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3], dst[n+4] = '3', ' ', '2', '0', 'L'
		n += 5
		n = putShort(dst, n, p)
		dst[n], dst[n+1], dst[n+2], dst[n+3] = '9', ' ', '0', 'L'
		n += 4
		n = putShort(dst, n, p2)
		dst[n], dst[n+1], dst[n+2] = '0', ' ', '0'
		n += 3

		paint.body = body[:base+n]
		paint.hasPendingDash = true
		paint.pendingDash = false
		return
	}

	var buf0, buf3, buf6, buf9, buf20 [24]byte
	sx0 := fmtI64(&buf0, x)
	sx3 := fmtI64(&buf3, x+3)
	sx6 := fmtI64(&buf6, x+6)
	sx9 := fmtI64(&buf9, x+9)
	sx20 := fmtI64(&buf20, x+scan.XS)

	need := 192 + len(fill1) + len(fill2) + (len(sx0)+len(sx3)+len(sx9)+len(sx20))*4 + len(sx6)*2
	body := slices.Grow(paint.body, need)
	base := len(body)
	dst := body[base:cap(body)]
	n := 0

	n += copy(dst[n:], `<path d="M`)
	n = putShort(dst, n, sx0)
	n += copy(dst[n:], ` 0L`)
	n = putShort(dst, n, sx3)
	n += copy(dst[n:], ` 0L`)
	n = putShort(dst, n, sx6)
	n += copy(dst[n:], ` 10L`)
	n = putShort(dst, n, sx3)
	n += copy(dst[n:], ` 20L`)
	n = putShort(dst, n, sx0)
	n += copy(dst[n:], ` 20" fill="`)
	if len(fill1) >= 5 && fill1[0] == 'u' && strings.HasPrefix(fill1, "url(#") {
		n += copy(dst[n:], `url(#`)
		offsets.push(base + n)
		n += copy(dst[n:], fill1[5:])
	} else {
		n = putShortStr(dst, n, fill1)
	}
	n += copy(dst[n:], `" stroke="none"/><path d="M`)
	n = putShort(dst, n, sx20)
	n += copy(dst[n:], ` 0L`)
	n = putShort(dst, n, sx9)
	n += copy(dst[n:], ` 0L`)
	n = putShort(dst, n, sx6)
	n += copy(dst[n:], ` 10L`)
	n = putShort(dst, n, sx9)
	n += copy(dst[n:], ` 20L`)
	n = putShort(dst, n, sx20)
	n += copy(dst[n:], ` 20" fill="`)
	if len(fill2) >= 5 && fill2[0] == 'u' && strings.HasPrefix(fill2, "url(#") {
		n += copy(dst[n:], `url(#`)
		offsets.push(base + n)
		n += copy(dst[n:], fill2[5:])
	} else {
		n = putShortStr(dst, n, fill2)
	}
	n += copy(dst[n:], `" stroke="none"/><path d="M`)
	n = putShort(dst, n, sx0)
	n += copy(dst[n:], ` 0L`)
	n = putShort(dst, n, sx3)
	n += copy(dst[n:], ` 0L`)
	n = putShort(dst, n, sx9)
	n += copy(dst[n:], ` 20L`)
	n = putShort(dst, n, sx20)
	n += copy(dst[n:], ` 20M`)
	n = putShort(dst, n, sx0)
	n += copy(dst[n:], ` 20L`)
	n = putShort(dst, n, sx3)
	n += copy(dst[n:], ` 20L`)
	n = putShort(dst, n, sx9)
	n += copy(dst[n:], ` 0L`)
	n = putShort(dst, n, sx20)
	n += copy(dst[n:], ` 0`)

	paint.body = body[:base+n]
	paint.hasPendingDash = true
	paint.pendingDash = false
}

func lineBand(paint *wavePaint, offsets *offsetList, x, y int64, dash bool, fill string) {
	paint.flushPending()
	body := paint.body
	body = append(body, `<path d="`...)
	body = cmdM(body, x+3, y)
	body = cmdL(body, x+9, 0)
	body = cmdL(body, x+scan.XS, 0)
	body = cmdL(body, x+scan.XS, scan.YS)
	body = cmdL(body, x+9, scan.YS)
	body = append(body, 'Z')
	paint.body = closeFillTracked(body, offsets, fill)

	hline(paint, x, 3, y, dash)

	paint.startStroke(false)
	p := paint.body
	p = cmdM(p, x+scan.XS, 0)
	p = cmdL(p, x+9, 0)
	p = cmdL(p, x+3, y)
	p = cmdL(p, x+9, scan.YS)
	p = cmdH(p, x+scan.XS)
	paint.body = p
}

func bandLine(paint *wavePaint, offsets *offsetList, x int64, fill string, y int64, dash bool) {
	paint.flushPending()
	body := paint.body
	body = append(body, `<path d="`...)
	body = cmdM(body, x, 0)
	body = cmdL(body, x+3, 0)
	body = cmdL(body, x+9, y)
	body = cmdL(body, x+3, scan.YS)
	body = cmdL(body, x, scan.YS)
	body = append(body, 'Z')
	paint.body = closeFillTracked(body, offsets, fill)

	paint.startStroke(false)
	p := paint.body
	p = cmdM(p, x, 0)
	p = cmdL(p, x+3, 0)
	p = cmdL(p, x+9, y)
	p = cmdL(p, x+3, scan.YS)
	p = cmdH(p, x)
	paint.body = p

	hline(paint, x+9, scan.XS-9, y, dash)
}

func slope(paint *wavePaint, x, y1, y2 int64, dash bool) {
	paint.startStroke(dash)
	p := paint.body
	p = cmdM(p, x, y1)
	p = cmdL(p, x+3, y1)
	p = cmdL(p, x+9, y2)
	p = cmdH(p, x+scan.XS)
	paint.body = p
}

func hline(paint *wavePaint, x, w, y int64, dash bool) {
	paint.startStroke(dash)
	p := paint.body
	p = cmdM(p, x, y)
	p = cmdH(p, x+w)
	paint.body = p
}

func rails(paint *wavePaint, x, w int64) {
	var bx, bxw [24]byte
	sx := fmtI64(&bx, x)
	sxw := fmtI64(&bxw, x+w)
	paint.startStroke(false)
	p := paint.body
	p = append(p, 'M')
	p = append(p, sx...)
	p = append(p, ` 0H`...)
	p = append(p, sxw...)
	p = append(p, 'M')
	p = append(p, sx...)
	p = append(p, ` 20H`...)
	p = append(p, sxw...)
	paint.body = p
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
	paint.body = edgeD(paint.body, c, x0, x1)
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

func drawRect(paint *wavePaint, offsets *offsetList, x, y, w, h int64, fill string) {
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
	if len(fill) >= 5 && fill[0] == 'u' && strings.HasPrefix(fill, "url(#") {
		body = append(body, `url(#`...)
		offsets.push(len(body))
		body = append(body, fill[5:]...)
	} else {
		body = append(body, fill...)
	}
	paint.body = append(body, `" stroke="none"/>`...)
}

func closeFillTracked(body []byte, offsets *offsetList, fill string) []byte {
	body = append(body, `" fill="`...)
	if len(fill) >= 5 && fill[0] == 'u' && strings.HasPrefix(fill, "url(#") {
		body = append(body, `url(#`...)
		offsets.push(len(body))
		body = append(body, fill[5:]...)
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
