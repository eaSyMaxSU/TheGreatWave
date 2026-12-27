package wave

import (
	"math"
	"strings"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
)

const tooBig = 1.0e15

type codeKind uint8

const (
	codeRise codeKind = iota
	codeFall
	codeRiseA
	codeFallA
	codeLow
	codeHigh
	codeMid
	codeDashL
	codeDashH
	codeX
	codeBus
	codeSoft
)

type code struct {
	kind codeKind
	a    byte
	b    byte
}

func busCode(n byte) code {
	return code{kind: codeBus, a: n}
}

func softCode(prev, next byte) code {
	return code{kind: codeSoft, a: prev, b: next}
}

type patKind uint8

const (
	patFill patKind = iota
	patLead
	patClock
)

type pat struct {
	at    int64
	extra int64
	times int64
	// Fill: code=s0, count=extra
	// Lead: lead=s0, hold=s1, holds=extra
	// Clock: s0, s1, s2, s3, extra, times
	s0   code
	s1   code
	s2   code
	s3   code
	kind patKind
}

type waveOut struct {
	pats         []pat
	inlinePat    [1]pat
	length       int64
	skip         int64
	gaps         []float64
	markers      []float64
	markerWidths []float64
	unseen       int
	hasWave      bool
	hasHatch     bool
	hasClock     bool
}

func visibleBricks(w *waveOut) int64 {
	if w.length > w.skip {
		return w.length - w.skip
	}
	return 0
}

func tooLong() *errs.Error {
	return errs.New(0, "wave is too long").With("wave.out_of_range", "Reduce the period, phase or waveform length.")
}

func timingScale(period float64, hscale int32) (float64, *errs.Error) {
	if period == 0.0 {
		period = 1.0
	}
	scale := period * float64(hscale)
	if math.IsNaN(period) || math.IsInf(period, 0) || period < 0.0 || hscale <= 0 ||
		math.IsNaN(scale) || math.IsInf(scale, 0) || scale > tooBig {
		return 0, tooLong()
	}
	return scale, nil
}

func compileWindow(wave string, period float64, hscale int32, phaseBricks, widthBricks float64) (*waveOut, *errs.Error) {
	w := new(waveOut)
	if _, _, err := compileWindowInto(w, wave, period, hscale, phaseBricks, widthBricks, true, nil); err != nil {
		return nil, err
	}
	return w, nil
}

func compileWindowInto(dst *waveOut, wave string, period float64, hscale int32, phaseBricks, widthBricks float64, trackMarkers bool, slots []scan.Slot) ([]nodeOrigin, int, *errs.Error) {
	scale, err := timingScale(period, hscale)
	if err != nil {
		return nil, 0, err
	}
	if math.IsNaN(phaseBricks) || math.IsInf(phaseBricks, 0) || math.Abs(phaseBricks) > tooBig ||
		math.IsNaN(widthBricks) || math.IsInf(widthBricks, 0) || widthBricks < 0.0 || widthBricks > tooBig*4.0 {
		return nil, 0, tooLong()
	}

	skip := int64(math.Floor(math.Max(phaseBricks, 0.0)))
	var visEnd int64
	if widthBricks >= tooBig {
		visEnd = math.MaxInt64
	} else {
		visEnd = satAdd64(satAdd64(skip, int64(math.Ceil(widthBricks))), 2)
	}
	left := phaseBricks * float64(scan.XS)
	right := left + widthBricks*float64(scan.XS)

	b := waveBuilder{
		pats:         dst.inlinePat[:0],
		skip:         skip,
		visEnd:       visEnd,
		waveLen:      len(wave),
		trackMarkers: trackMarkers,
		markers: markerTracker{
			skip:  skip,
			left:  left,
			right: right,
		},
	}

	var origins []nodeOrigin
	slotCursor := len(slots)
	if len(slots) > 0 {
		namedCount := 0
		for i := range slots {
			if !slots[i].Skip {
				namedCount++
			}
		}
		if namedCount > 0 {
			origins = make([]nodeOrigin, 0, namedCount)
			slotCursor = 0
			for slotCursor < len(slots) && slots[slotCursor].Skip {
				slotCursor++
			}
		}
	}

	var gaps []float64
	var prev byte
	hasPrev := false
	symIdx := 0
	canFastSkip := scale == 1.0 && !trackMarkers && len(slots) == 0

	segs := newSegments(wave)
	for {
		if canFastSkip && !segs.sub {
			if b.length+18 <= b.skip {
				rem := segs.remaining
				for len(rem) >= 8 && b.length+18 <= b.skip {
					w := readU64LE(rem)
					if !scan.Is8Digits(w) {
						break
					}
					if len(rem) > 8 && (rem[8] == '.' || rem[8] == '|') {
						prev = rem[6]
						hasPrev = true
						segs.prev = prev
						b.length += 14
						rem = rem[7:]
						break
					}
					prev = rem[7]
					hasPrev = true
					segs.prev = prev
					b.length += 16
					rem = rem[8:]
				}
				segs.remaining = rem
			} else if b.length >= b.visEnd {
				rem := segs.remaining
				for len(rem) >= 8 && b.length+16 <= int64(tooBig) {
					w := readU64LE(rem)
					if w == dots8 {
						b.length += 16
						rem = rem[8:]
					} else if scan.Is8Digits(w) {
						prev = rem[7]
						hasPrev = true
						segs.prev = prev
						b.length += 16
						rem = rem[8:]
					} else {
						break
					}
				}
				segs.remaining = rem
			}
		}

		seg, ok := segs.next()
		if !ok {
			break
		}
		extra := seg.extra(scale)
		start := b.length
		segLen := len(seg.symbols)
		repeats := float64(segLen)
		if hasPrev && !seg.continued {
			if err := pushTrans(&b, prev, seg.code, extra, repeats); err != nil {
				return nil, 0, err
			}
		} else {
			if err := pushFirst(&b, seg.code, extra, repeats); err != nil {
				return nil, 0, err
			}
		}
		if slotCursor < len(slots) {
			segEnd := symIdx + segLen
			for slotCursor < len(slots) && slotCursor < segEnd {
				if slots[slotCursor].Skip {
					slotCursor++
					continue
				}
				pb, err := seg.prefixBricks(slotCursor-symIdx, scale)
				if err != nil {
					return nil, 0, err
				}
				pos, ok := checkedAdd64(start, pb)
				if !ok {
					return nil, 0, tooLong()
				}
				origins = append(origins, nodeOrigin{
					slotIdx: slotCursor,
					origin:  float64(pos) * float64(scan.XS),
				})
				slotCursor++
				for slotCursor < len(slots) && slots[slotCursor].Skip {
					slotCursor++
				}
			}
		}
		symIdx += segLen
		if seg.hasGap {
			for i := 0; i < segLen; i++ {
				if seg.symbols[i] == '|' {
					lo, err := seg.prefixBricks(i, scale)
					if err != nil {
						return nil, 0, err
					}
					hi, err := seg.prefixBricks(i+1, scale)
					if err != nil {
						return nil, 0, err
					}
					center := float64(start) + (float64(lo)+float64(hi))/2.0
					x := (center - phaseBricks) * float64(scan.XS)
					if x >= 0.0 && x <= widthBricks*float64(scan.XS) {
						gaps = append(gaps, x)
					}
				}
			}
		}
		prev = seg.code
		hasPrev = true
	}

	unseen, marks, widths := b.markers.finish()
	dst.pats = b.pats
	dst.length = b.length
	dst.skip = skip
	dst.gaps = gaps
	dst.markers = marks
	dst.markerWidths = widths
	dst.unseen = unseen
	dst.hasWave = true
	dst.hasHatch = b.hasHatch
	dst.hasClock = b.hasClock
	return origins, symIdx, nil
}

// nodePositions computes actual symbol origins (without phase/crop) for every
// symbol in wave.
func nodePositions(wave string, period float64, hscale int32) ([]float64, *errs.Error) {
	scale, err := timingScale(period, hscale)
	if err != nil {
		return nil, err
	}
	var positions []float64
	var start int64
	segs := newSegments(wave)
	for {
		seg, ok := segs.next()
		if !ok {
			break
		}
		for i := 0; i < len(seg.symbols); i++ {
			pb, err := seg.prefixBricks(i, scale)
			if err != nil {
				return nil, err
			}
			pos, ok := checkedAdd64(start, pb)
			if !ok {
				return nil, tooLong()
			}
			positions = append(positions, float64(pos)*float64(scan.XS))
		}
		pbEnd, err := seg.prefixBricks(len(seg.symbols), scale)
		if err != nil {
			return nil, err
		}
		nextStart, ok := boundedAdd(start, pbEnd)
		if !ok {
			return nil, tooLong()
		}
		start = nextStart
	}
	return positions, nil
}

// nodeOrigin records the computed brick origin (in pixels) for one named slot.
type nodeOrigin struct {
	slotIdx int
	origin  float64
}

// selectedNodePositions computes only the origins requested by non-skip slots
// in slots, plus the total symbol count in wave.
func selectedNodePositions(wave string, period float64, hscale int32, slots []scan.Slot) ([]nodeOrigin, int, *errs.Error) {
	scale, err := timingScale(period, hscale)
	if err != nil {
		return nil, 0, err
	}
	namedCount := 0
	for i := range slots {
		if !slots[i].Skip {
			namedCount++
		}
	}
	if namedCount == 0 {
		return nil, countWaveSymbols(wave), nil
	}

	origins := make([]nodeOrigin, 0, namedCount)
	slotCursor := 0
	for slotCursor < len(slots) && slots[slotCursor].Skip {
		slotCursor++
	}

	var start int64
	symIdx := 0
	segs := newSegments(wave)
	for slotCursor < len(slots) {
		seg, ok := segs.next()
		if !ok {
			break
		}
		segLen := len(seg.symbols)
		segEnd := symIdx + segLen
		for slotCursor < len(slots) && slotCursor < segEnd {
			if slots[slotCursor].Skip {
				slotCursor++
				continue
			}
			pb, err := seg.prefixBricks(slotCursor-symIdx, scale)
			if err != nil {
				return nil, 0, err
			}
			pos, ok := checkedAdd64(start, pb)
			if !ok {
				return nil, 0, tooLong()
			}
			origins = append(origins, nodeOrigin{
				slotIdx: slotCursor,
				origin:  float64(pos) * float64(scan.XS),
			})
			slotCursor++
			for slotCursor < len(slots) && slots[slotCursor].Skip {
				slotCursor++
			}
		}
		if slotCursor >= len(slots) {
			symIdx = segEnd
			break
		}
		pbEnd, err := seg.prefixBricks(segLen, scale)
		if err != nil {
			return nil, 0, err
		}
		nextStart, ok := boundedAdd(start, pbEnd)
		if !ok {
			return nil, 0, tooLong()
		}
		start = nextStart
		symIdx = segEnd
	}
	symbolCount := symIdx + countWaveSymbols(segs.remaining)
	return origins, symbolCount, nil
}

func countWaveSymbols(s string) int {
	if len(s) == 0 {
		return 0
	}
	if !strings.ContainsAny(s, "<>") {
		return len(s)
	}
	return len(s) - strings.Count(s, "<") - strings.Count(s, ">")
}

type waveSegment struct {
	code      byte
	continued bool
	sub       bool
	hasGap    bool
	symbols   string
}

func (s waveSegment) extra(scale float64) float64 {
	if s.sub {
		return scale*0.5 - 1.0
	}
	return scale - 1.0
}

func (s waveSegment) prefixBricks(count int, scale float64) (int64, *errs.Error) {
	if count == 0 {
		return 0, nil
	}
	extra := s.extra(scale)
	if _, ok := x5(s.code); ok {
		ex, ok := jsIter(extra)
		if !ok {
			return 0, tooLong()
		}
		half := 1 + ex
		p1, ok := checkedMul64(int64(count), 2)
		if !ok {
			return 0, tooLong()
		}
		p2, ok := checkedMul64(p1, half)
		if !ok {
			return 0, tooLong()
		}
		return p2, nil
	}
	n, ok := uniformCount(float64(count), extra)
	if !ok {
		return 0, tooLong()
	}
	return n, nil
}

type segments struct {
	remaining string
	prev      byte
	sub       bool
}

func newSegments(wave string) segments {
	return segments{
		remaining: wave,
		prev:      'x',
	}
}

func (s *segments) next() (waveSegment, bool) {
	rem := s.remaining
	for len(rem) > 0 && (rem[0] == '<' || rem[0] == '>') {
		s.sub = rem[0] == '<'
		rem = rem[1:]
	}
	if len(rem) == 0 {
		s.remaining = rem
		return waveSegment{}, false
	}
	first := rem[0]
	continued := first == '.' || first == '|'
	c := first
	if continued {
		c = s.prev
	}
	hasGap := first == '|'
	rlen := len(rem)
	n := 1
	if n < rlen && (rem[n] == '.' || rem[n] == '|') {
		for n+32 <= rlen {
			if readU64LE(rem[n:]) == dots8 &&
				readU64LE(rem[n+8:]) == dots8 &&
				readU64LE(rem[n+16:]) == dots8 &&
				readU64LE(rem[n+24:]) == dots8 {
				n += 32
			} else {
				break
			}
		}
		for n+8 <= rlen {
			if readU64LE(rem[n:]) == dots8 {
				n += 8
			} else {
				break
			}
		}
		for n < rlen {
			ch := rem[n]
			if ch == '.' {
				n++
			} else if ch == '|' {
				hasGap = true
				n++
			} else {
				break
			}
		}
	}
	syms := rem[:n]
	s.remaining = rem[n:]
	s.prev = c
	return waveSegment{
		code:      c,
		continued: continued,
		sub:       s.sub,
		hasGap:    hasGap,
		symbols:   syms,
	}, true
}

type markerSpan struct {
	start int64
	end   int64
}

type markerTracker struct {
	unseen     int
	marks      []float64
	widths     []float64
	skip       int64
	left       float64
	right      float64
	hasPending bool
	pending    markerSpan
}

func (m *markerTracker) flushSpan(start, end int64) {
	if float64(end) <= m.left {
		m.unseen++
		return
	}
	visStart := math.Max(float64(start), m.left)
	visEnd := math.Min(float64(end), m.right)
	if visStart >= visEnd {
		return
	}
	m.marks = append(m.marks, (visStart+visEnd)/2.0-float64(m.skip*scan.XS))
	m.widths = append(m.widths, visEnd-visStart)
}

func (m *markerTracker) push(at, end int64, bus bool, hasLead bool, lead code) {
	at *= scan.XS
	end *= scan.XS
	if bus && !hasLead && m.hasPending && m.pending.end == at {
		m.pending.end = end
		return
	}
	if m.hasPending {
		start := m.pending.start
		prevEnd := m.pending.end
		m.hasPending = false
		if hasLead && lead.kind == codeSoft {
			if prevCode, ok := x4(lead.a); ok && prevCode.kind == codeBus {
				prevEnd = at + scan.XLabel
			}
		}
		m.flushSpan(start, prevEnd)
	}
	if bus {
		start := at
		if hasLead {
			start += scan.XLabel
		}
		m.hasPending = true
		m.pending = markerSpan{start: start, end: end}
	}
}

func (m *markerTracker) finish() (int, []float64, []float64) {
	if m.hasPending {
		m.hasPending = false
		m.flushSpan(m.pending.start, m.pending.end)
	}
	return m.unseen, m.marks, m.widths
}

type waveBuilder struct {
	pats         []pat
	length       int64
	skip         int64
	visEnd       int64
	waveLen      int
	trackMarkers bool
	hasHatch     bool
	hasClock     bool
	markers      markerTracker
}

func (b *waveBuilder) addFill(c code, count int64) bool {
	if count <= 0 {
		return true
	}
	at := b.length
	end, ok := boundedAdd(at, count)
	if !ok {
		return false
	}
	if b.trackMarkers {
		b.markers.push(at, end, c.kind == codeBus, false, code{})
	}
	b.length = end
	if end > b.skip && at < b.visEnd {
		if codeNeedsHatch(c) {
			b.hasHatch = true
		}
		if len(b.pats) > 0 {
			last := &b.pats[len(b.pats)-1]
			if last.kind == patFill && last.s0 == c {
				nextCount, ok := checkedAdd64(last.extra, count)
				if !ok {
					return false
				}
				last.extra = nextCount
				return true
			}
		}
		b.pats = append(b.pats, pat{
			kind:  patFill,
			at:    at,
			s0:    c,
			extra: count,
		})
	}
	return true
}

func (b *waveBuilder) addLead(lead, hold code, holds int64) bool {
	if holds < 0 {
		holds = 0
	}
	if isFlat(lead) && lead == hold {
		return b.addFill(hold, 1+holds)
	}
	at := b.length
	n := 1 + holds
	end, ok := boundedAdd(at, n)
	if !ok {
		return false
	}
	if b.trackMarkers {
		b.markers.push(at, end, hold.kind == codeBus, true, lead)
	}
	b.length = end
	if end > b.skip && at < b.visEnd {
		if !b.hasHatch && (codeNeedsHatch(lead) || (holds > 0 && codeNeedsHatch(hold))) {
			b.hasHatch = true
		}
		if len(b.pats) == cap(b.pats) && cap(b.pats) <= 1 && b.waveLen > 4 {
			visSpan := b.visEnd - b.skip
			hint := b.waveLen + 1
			if visSpan > 0 && visSpan < int64(hint)*2 {
				h := int(visSpan/2) + 4
				if h < hint {
					hint = h
				}
			}
			if hint > 4096 {
				hint = 4096
			}
			if hint > cap(b.pats) {
				grown := make([]pat, len(b.pats), hint)
				copy(grown, b.pats)
				b.pats = grown
			}
		}
		b.pats = append(b.pats, pat{
			kind:  patLead,
			at:    at,
			s0:    lead,
			s1:    hold,
			extra: holds,
		})
	}
	return true
}

func (b *waveBuilder) addClock(s0, s1, s2, s3 code, extra, times int64) bool {
	if times <= 0 {
		return true
	}
	p1, ok := checkedMul64(times, 2)
	if !ok {
		return false
	}
	bricks, ok := checkedMul64(p1, extra+1)
	if !ok {
		return false
	}
	at := b.length
	end, ok := boundedAdd(at, bricks)
	if !ok {
		return false
	}
	if b.trackMarkers {
		b.markers.push(at, end, false, false, code{})
	}
	b.length = end
	if end > b.skip && at < b.visEnd {
		b.hasClock = true
		if !b.hasHatch && codeNeedsHatch(s3) {
			b.hasHatch = true
		}
		if len(b.pats) > 0 {
			last := &b.pats[len(b.pats)-1]
			if last.kind == patClock && last.s0 == s0 && last.s1 == s1 && last.s2 == s2 && last.s3 == s3 && last.extra == extra {
				nextTimes, ok := checkedAdd64(last.times, times)
				if !ok {
					return false
				}
				last.times = nextTimes
				return true
			}
		}
		b.pats = append(b.pats, pat{
			kind:  patClock,
			at:    at,
			s0:    s0,
			s1:    s1,
			s2:    s2,
			s3:    s3,
			extra: extra,
			times: times,
		})
	}
	return true
}

func jsIter(limit float64) (int64, bool) {
	if math.IsNaN(limit) || math.IsInf(limit, 0) {
		return 0, false
	}
	if limit <= 0.0 {
		return 0, true
	}
	if limit > tooBig {
		return 0, false
	}
	return int64(math.Ceil(limit)), true
}

func boundedAdd(a, b int64) (int64, bool) {
	sum, ok := checkedAdd64(a, b)
	if !ok || sum > int64(tooBig) {
		return 0, false
	}
	return sum, true
}

func checkedAdd64(a, b int64) (int64, bool) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, false
	}
	return a + b, true
}

func checkedMul64(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64) {
		return 0, false
	}
	res := a * b
	if res/a != b {
		return 0, false
	}
	return res, true
}

func satAdd64(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

func uniformCount(times, extra float64) (int64, bool) {
	if extra == 0.0 && times <= tooBig/2.0 {
		return int64(times) * 2, true
	}
	n := times * 2.0 * (extra + 1.0)
	it, ok := jsIter(n - 1.0)
	if !ok {
		return 0, false
	}
	return 1 + it, true
}

func holdCount(times, extra float64) (int64, bool) {
	if extra == 0.0 && times <= tooBig/2.0 {
		v := int64(times)*2 - 1
		if v < 0 {
			return 0, true
		}
		return v, true
	}
	return jsIter(times*2.0*(extra+1.0) - 1.0)
}

func pushFirst(b *waveBuilder, c byte, extra, repeats float64) *errs.Error {
	if s2, ok := x5(c); ok {
		edge, ok := x1(c)
		if !ok {
			return tooLong()
		}
		s1, ok := x4(c)
		if !ok {
			s1 = code{kind: codeX}
		}
		s3 := x6(c)
		ex, ok := jsIter(extra)
		if !ok {
			return tooLong()
		}
		rep, ok := jsIter(repeats)
		if !ok {
			return tooLong()
		}
		if !b.addClock(edge, s1, s2, s3, ex, rep) {
			return tooLong()
		}
	} else if c4, ok := x4(c); ok {
		cnt, ok := uniformCount(repeats, extra)
		if !ok || !b.addFill(c4, cnt) {
			return tooLong()
		}
	} else {
		cnt, ok := uniformCount(repeats, extra)
		if !ok || !b.addFill(code{kind: codeX}, cnt) {
			return tooLong()
		}
	}
	return nil
}

func pushTrans(b *waveBuilder, prev, next byte, extra, times float64) *errs.Error {
	if edge, ok := x1(next); ok {
		s0, gated := xclude(prev, next)
		if !gated {
			s0 = edge
		}
		s1, ok := x4(next)
		if !ok {
			s1 = code{kind: codeX}
		}
		if s2, ok := x5(next); ok {
			s3 := x6(next)
			t, ok := jsIter(times)
			if !ok {
				return tooLong()
			}
			ex, ok := jsIter(extra)
			if !ok {
				return tooLong()
			}
			if s0 != edge && t > 0 {
				if !b.addClock(s0, s1, s2, s3, ex, 1) || !b.addClock(edge, s1, s2, s3, ex, t-1) {
					return tooLong()
				}
			} else {
				if !b.addClock(s0, s1, s2, s3, ex, t) {
					return tooLong()
				}
			}
		} else {
			holds, ok := holdCount(times, extra)
			if !ok || !b.addLead(s0, s1, holds) {
				return tooLong()
			}
		}
		return nil
	}
	if !hasX2(next) || !hasY1(prev) {
		cnt, ok := uniformCount(times, extra)
		if !ok || !b.addFill(code{kind: codeX}, cnt) {
			return tooLong()
		}
		return nil
	}
	hold, ok := x4(next)
	if !ok {
		hold = code{kind: codeX}
	}
	holds, ok := holdCount(times, extra)
	if !ok || !b.addLead(softCode(prev, next), hold, holds) {
		return tooLong()
	}
	return nil
}

func isFlat(c code) bool {
	switch c.kind {
	case codeLow, codeHigh, codeMid, codeDashL, codeDashH, codeX, codeBus:
		return true
	default:
		return false
	}
}

func x1(c byte) (code, bool) {
	switch c {
	case 'p', 'h':
		return code{kind: codeRise}, true
	case 'n', 'l':
		return code{kind: codeFall}, true
	case 'P', 'H':
		return code{kind: codeRiseA}, true
	case 'N', 'L':
		return code{kind: codeFallA}, true
	default:
		return code{}, false
	}
}

func x5(c byte) (code, bool) {
	switch c {
	case 'p', 'P':
		return code{kind: codeFall}, true
	case 'n', 'N':
		return code{kind: codeRise}, true
	default:
		return code{}, false
	}
}

func x6(c byte) code {
	if c == 'n' || c == 'N' {
		return code{kind: codeHigh}
	}
	return code{kind: codeLow}
}

func x4(c byte) (code, bool) {
	switch c {
	case 'p', 'P', 'h', 'H', '1':
		return code{kind: codeHigh}, true
	case 'n', 'N', 'l', 'L', '0':
		return code{kind: codeLow}, true
	case 'x':
		return code{kind: codeX}, true
	case 'd':
		return code{kind: codeDashL}, true
	case 'u':
		return code{kind: codeDashH}, true
	case 'z':
		return code{kind: codeMid}, true
	case '=', '2':
		return busCode(2), true
	default:
		if c >= '3' && c <= '9' {
			return busCode(c - '0'), true
		}
		return code{}, false
	}
}

func xclude(prev, next byte) (code, bool) {
	switch {
	case (prev == 'h' || prev == 'H') && next == 'p',
		(prev == 'n' || prev == 'N') && next == 'h':
		return code{kind: codeHigh}, true
	case (prev == 'l' || prev == 'L') && next == 'n',
		(prev == 'p' || prev == 'P') && next == 'l':
		return code{kind: codeLow}, true
	default:
		return code{}, false
	}
}

func hasY1(c byte) bool {
	switch c {
	case 'p', 'P', 'l', 'L', '0', 'n', 'N', 'h', 'H', '1', 'x', 'd', 'u', 'z', '=':
		return true
	default:
		return c >= '2' && c <= '9'
	}
}

func hasX2(c byte) bool {
	switch c {
	case '0', '1', 'x', 'd', 'u', 'z', '=':
		return true
	default:
		return c >= '2' && c <= '9'
	}
}
