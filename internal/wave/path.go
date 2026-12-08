package wave

import (
	"errors"
	"math"
	"strconv"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
)

const maxPathCoordinate = 1e9

type fpoint struct {
	x float64
	y float64
}

func pathExtent(path string) (float64, *errs.Error) {
	p := pathParser{bytes: path}
	command := byte('M')
	previous := byte(' ')
	var point fpoint
	start := point
	control := point
	xmax := 0.0

	for p.more() {
		b := p.bytes[p.pos]
		if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') {
			command = b
			p.pos++
			p.canComma = false
		} else if previous == ' ' {
			return 0, p.err("path must begin with M")
		} else if previous == 'Z' {
			return 0, p.err("expected a path command")
		}

		kind := command
		if kind >= 'a' && kind <= 'z' {
			kind -= 'a' - 'A'
		}
		if previous == ' ' && kind != 'M' {
			return 0, p.err("path must begin with M")
		}
		relative := command >= 'a' && command <= 'z'
		var origin fpoint
		if relative {
			origin = point
		}
		old := point

		switch kind {
		case 'M', 'L', 'T':
			pt, err := p.point(origin)
			if err != nil {
				return 0, err
			}
			point = pt
			if kind == 'M' {
				start = point
			}
			if kind == 'T' {
				c := old
				if previous == 'Q' || previous == 'T' {
					c = reflectPoint(control, old)
				}
				xmax = math.Max(xmax, quadMax(old.x, c.x, point.x))
				control = c
			}
		case 'H':
			v, err := p.number()
			if err != nil {
				return 0, err
			}
			point.x = v + origin.x
		case 'V':
			v, err := p.number()
			if err != nil {
				return 0, err
			}
			point.y = v + origin.y
		case 'C', 'S':
			var c1 fpoint
			var err *errs.Error
			if kind == 'C' {
				c1, err = p.point(origin)
				if err != nil {
					return 0, err
				}
			} else if previous == 'C' || previous == 'S' {
				c1 = reflectPoint(control, old)
			} else {
				c1 = old
			}
			c2, err := p.point(origin)
			if err != nil {
				return 0, err
			}
			pt, err := p.point(origin)
			if err != nil {
				return 0, err
			}
			point = pt
			xmax = math.Max(xmax, cubicMax(old.x, c1.x, c2.x, point.x))
			control = c2
		case 'Q':
			c, err := p.point(origin)
			if err != nil {
				return 0, err
			}
			pt, err := p.point(origin)
			if err != nil {
				return 0, err
			}
			control = c
			point = pt
			xmax = math.Max(xmax, quadMax(old.x, control.x, point.x))
		case 'A':
			rx, err := p.number()
			if err != nil {
				return 0, err
			}
			ry, err := p.number()
			if err != nil {
				return 0, err
			}
			if rx < 0.0 || ry < 0.0 {
				return 0, p.err("arc radii must be nonnegative")
			}
			angle, err := p.number()
			if err != nil {
				return 0, err
			}
			large, err := p.flag()
			if err != nil {
				return 0, err
			}
			sweep, err := p.flag()
			if err != nil {
				return 0, err
			}
			pt, err := p.point(origin)
			if err != nil {
				return 0, err
			}
			point = pt
			m, ok := arcMax(old, point, rx, ry, angle, large, sweep)
			if !ok {
				return 0, p.err("arc geometry is out of range")
			}
			xmax = math.Max(xmax, m)
		case 'Z':
			point = start
		default:
			return 0, p.err("unsupported SVG path command")
		}

		if err := p.checkPoint(point); err != nil {
			return 0, err
		}
		xmax = math.Max(xmax, point.x)
		previous = kind
		if kind == 'M' {
			if relative {
				command = 'l'
			} else {
				command = 'L'
			}
		}
	}
	return xmax, nil
}

func reflectPoint(control, point fpoint) fpoint {
	return fpoint{
		x: 2.0*point.x - control.x,
		y: 2.0*point.y - control.y,
	}
}

func quadMax(a, b, c float64) float64 {
	xmax := math.Max(a, c)
	den := (b - a) - (c - b)
	if den != 0.0 {
		t := (b - a) / den
		if t > 0.0 && t < 1.0 {
			u := 1.0 - t
			xmax = math.Max(xmax, u*u*a+2.0*u*t*b+t*t*c)
		}
	}
	return xmax
}

func cubicMax(a, b, c, d float64) float64 {
	xmax := math.Max(a, d)
	d0 := b - a
	d1 := c - b
	d2 := d - c
	aa := d0 - 2.0*d1 + d2
	bb := 2.0 * (d1 - d0)
	cc := d0
	scale := math.Max(math.Abs(aa), math.Max(math.Abs(bb), math.Abs(cc)))
	if scale == 0.0 {
		return xmax
	}
	aa /= scale
	bb /= scale
	cc /= scale
	visit := func(t float64) {
		if t > 0.0 && t < 1.0 {
			u := 1.0 - t
			xmax = math.Max(xmax, u*u*u*a+3.0*u*u*t*b+3.0*u*t*t*c+t*t*t*d)
		}
	}
	if aa == 0.0 {
		if bb != 0.0 {
			visit(-cc / bb)
		}
	} else {
		disc := bb*bb - 4.0*aa*cc
		if disc >= 0.0 {
			q := -0.5 * (bb + math.Copysign(math.Sqrt(disc), bb))
			visit(q / aa)
			if q != 0.0 {
				visit(cc / q)
			}
		}
	}
	return xmax
}

const f64Epsilon = 0x1p-52

func remEuclid(x, y float64) float64 {
	r := math.Mod(x, y)
	if r < 0.0 {
		r += math.Abs(y)
	}
	return r
}

func arcMax(a, b fpoint, rx, ry, degrees float64, large, sweep bool) (float64, bool) {
	xmax := math.Max(a.x, b.x)
	if rx == 0.0 || ry == 0.0 || a == b {
		return xmax, true
	}
	phi := math.Mod(degrees, 360.0) * (math.Pi / 180.0)
	sin, cos := math.Sincos(phi)
	dx := (a.x - b.x) / 2.0
	dy := (a.y - b.y) / 2.0
	xp := cos*dx + sin*dy
	yp := -sin*dx + cos*dy

	correction := math.Hypot(xp/rx, yp/ry)
	if correction > 1.0 {
		if !math.IsNaN(correction) && !math.IsInf(correction, 0) {
			rx *= correction
			ry *= correction
		} else {
			lx := math.Log(math.Abs(xp)) - math.Log(rx)
			ly := math.Log(math.Abs(yp)) - math.Log(ry)
			peak := math.Max(lx, ly)
			logScale := peak + 0.5*math.Log(math.Exp(2.0*(lx-peak))+math.Exp(2.0*(ly-peak)))
			rx = math.Exp(math.Log(rx) + logScale)
			ry = math.Exp(math.Log(ry) + logScale)
		}
	}
	if math.IsNaN(rx) || math.IsInf(rx, 0) || math.IsNaN(ry) || math.IsInf(ry, 0) || math.Max(rx, ry) > 1e12 {
		return 0, false
	}
	ux, uy := xp/rx, yp/ry
	norm := math.Hypot(ux, uy)
	if norm == 0.0 || math.IsNaN(norm) || math.IsInf(norm, 0) {
		return 0, false
	}
	k := math.Sqrt(math.Max(1.0-norm*norm, 0.0))
	if large == sweep {
		k = -k
	}
	cxp := k * rx * (uy / norm)
	cyp := -k * ry * (ux / norm)
	cx := cos*cxp - sin*cyp + (a.x+b.x)/2.0
	begin := math.Atan2((yp-cyp)/ry, (xp-cxp)/rx)
	end := math.Atan2((-yp-cyp)/ry, (-xp-cxp)/rx)
	const tau = 2.0 * math.Pi
	var delta float64
	if sweep {
		delta = remEuclid(end-begin, tau)
	} else {
		delta = -remEuclid(begin-end, tau)
	}
	if large && delta == 0.0 {
		delta = tau
	}
	angle := math.Atan2(-ry*sin, rx*cos)
	for _, theta := range [2]float64{angle, angle + math.Pi} {
		var distance float64
		if sweep {
			distance = remEuclid(theta-begin, tau)
		} else {
			distance = remEuclid(begin-theta, tau)
		}
		if distance <= math.Abs(delta)+64.0*f64Epsilon {
			xmax = math.Max(xmax, cx+rx*cos*math.Cos(theta)-ry*sin*math.Sin(theta))
		}
	}
	return xmax, true
}

type pathParser struct {
	bytes    string
	pos      int
	canComma bool
}

func (p *pathParser) err(text string) *errs.Error {
	return errs.Errorf(p.pos, "invalid piecewise path: %s", text)
}

func (p *pathParser) more() bool {
	for p.pos < len(p.bytes) && isPathASCIIWhitespace(p.bytes[p.pos]) {
		p.pos++
	}
	return p.pos < len(p.bytes)
}

func isPathASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func (p *pathParser) separator() *errs.Error {
	p.more()
	if p.pos < len(p.bytes) && p.bytes[p.pos] == ',' {
		if !p.canComma {
			return p.err("unexpected comma after a path command")
		}
		p.pos++
		p.more()
	}
	return nil
}

func (p *pathParser) number() (float64, *errs.Error) {
	if err := p.separator(); err != nil {
		return 0, err
	}
	start := p.pos
	if p.pos < len(p.bytes) && (p.bytes[p.pos] == '+' || p.bytes[p.pos] == '-') {
		p.pos++
	}
	digits := 0
	for p.pos < len(p.bytes) && p.bytes[p.pos] >= '0' && p.bytes[p.pos] <= '9' {
		digits++
		p.pos++
	}
	if p.pos < len(p.bytes) && p.bytes[p.pos] == '.' {
		p.pos++
		for p.pos < len(p.bytes) && p.bytes[p.pos] >= '0' && p.bytes[p.pos] <= '9' {
			digits++
			p.pos++
		}
	}
	if digits == 0 {
		return 0, p.err("expected a number")
	}
	if p.pos < len(p.bytes) && (p.bytes[p.pos] == 'e' || p.bytes[p.pos] == 'E') {
		p.pos++
		if p.pos < len(p.bytes) && (p.bytes[p.pos] == '+' || p.bytes[p.pos] == '-') {
			p.pos++
		}
		exponent := p.pos
		for p.pos < len(p.bytes) && p.bytes[p.pos] >= '0' && p.bytes[p.pos] <= '9' {
			p.pos++
		}
		if p.pos == exponent {
			return 0, p.err("expected exponent digits")
		}
	}
	value, err := strconv.ParseFloat(p.bytes[start:p.pos], 64)
	if (err != nil && !errors.Is(err, strconv.ErrRange)) || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > maxPathCoordinate {
		return 0, p.err("coordinate is out of range")
	}
	p.canComma = true
	return value, nil
}

func (p *pathParser) point(origin fpoint) (fpoint, *errs.Error) {
	x, err := p.number()
	if err != nil {
		return fpoint{}, err
	}
	y, err := p.number()
	if err != nil {
		return fpoint{}, err
	}
	pt := fpoint{x: x + origin.x, y: y + origin.y}
	if err := p.checkPoint(pt); err != nil {
		return fpoint{}, err
	}
	return pt, nil
}

func (p *pathParser) checkPoint(pt fpoint) *errs.Error {
	if math.IsNaN(pt.x) || math.IsInf(pt.x, 0) || math.IsNaN(pt.y) || math.IsInf(pt.y, 0) ||
		math.Max(math.Abs(pt.x), math.Abs(pt.y)) > maxPathCoordinate {
		return p.err("coordinate is out of range")
	}
	return nil
}

func (p *pathParser) flag() (bool, *errs.Error) {
	if err := p.separator(); err != nil {
		return false, err
	}
	if p.pos >= len(p.bytes) {
		return false, p.err("arc flag must be 0 or 1")
	}
	var value bool
	switch p.bytes[p.pos] {
	case '0':
		value = false
	case '1':
		value = true
	default:
		return false, p.err("arc flag must be 0 or 1")
	}
	p.pos++
	p.canComma = true
	return value, nil
}
