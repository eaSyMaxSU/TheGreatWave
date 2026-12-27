package wave

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
)

const waveSymbols = "p n P N h l H L 0 1 x d u z = 2-9 . | < >"

type openGroup struct {
	x           int64
	start       int
	hasName     bool
	name        string
	offset      int
	leading     []string
	trailing    string
	hasTrailing bool
}

// waveClass: 0 = invalid, 1 = valid wave symbol, 2 = ASCII whitespace.
var waveClass = func() [256]byte {
	var t [256]byte
	const syms = "pnPNhlHL0123456789xduz=.|<>"
	for i := 0; i < len(syms); i++ {
		t[syms[i]] = 1
	}
	t[' '] = 2
	t['\t'] = 2
	t['\n'] = 2
	t['\r'] = 2
	t[0x0c] = 2
	return t
}()

const dots8 uint64 = 0x2e2e2e2e2e2e2e2e

func readU64LE(s string) uint64 {
	_ = s[7]
	return uint64(s[0]) |
		uint64(s[1])<<8 |
		uint64(s[2])<<16 |
		uint64(s[3])<<24 |
		uint64(s[4])<<32 |
		uint64(s[5])<<40 |
		uint64(s[6])<<48 |
		uint64(s[7])<<56
}

func trimLeftSpace(s string) string {
	i := 0
	n := len(s)
	for i < n {
		b := s[i]
		if b < 0x80 {
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v' {
				i++
				continue
			}
			return s[i:]
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			return s[i:]
		}
		i += w
	}
	return ""
}

func trimRightSpace(s string) string {
	i := len(s)
	for i > 0 {
		b := s[i-1]
		if b < 0x80 {
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v' {
				i--
				continue
			}
			return s[:i]
		}
		r, w := utf8.DecodeLastRuneInString(s[:i])
		if !unicode.IsSpace(r) {
			return s[:i]
		}
		i -= w
	}
	return ""
}

func scanUnquotedWaveBody(body string) (wave string, spaced bool, arrowPos, semiPos int, ok bool) {
	n := len(body)
	if n == 0 || body[0] == '\'' || body[0] == '"' || strings.HasPrefix(body, "path ") {
		return "", false, -1, -1, false
	}
	i := 0
	waveEnd := 0
	pendingSpace := false
	for i < n {
		for i+32 <= n {
			w0 := readU64LE(body[i:])
			w1 := readU64LE(body[i+8:])
			w2 := readU64LE(body[i+16:])
			w3 := readU64LE(body[i+24:])
			if w0 == dots8 && w1 == dots8 && w2 == dots8 && w3 == dots8 {
				if pendingSpace {
					spaced = true
					pendingSpace = false
				}
				i += 32
				waveEnd = i
				continue
			}
			break
		}
		for i+8 <= n {
			w := readU64LE(body[i:])
			if w == dots8 || scan.Is8Digits(w) {
				if pendingSpace {
					spaced = true
					pendingSpace = false
				}
				i += 8
				waveEnd = i
				continue
			}
			break
		}
		if i >= n {
			break
		}
		b := body[i]
		if b == ';' {
			return body[:waveEnd], spaced, -1, i, true
		}
		if b == '=' && i+1 < n && body[i+1] == '>' {
			semi := findOutsideSemi(body[i+2:])
			if semi >= 0 {
				semi += i + 2
			}
			return body[:waveEnd], spaced, i, semi, true
		}
		cls := waveClass[b]
		if cls == 1 {
			if pendingSpace {
				spaced = true
				pendingSpace = false
			}
			i++
			waveEnd = i
		} else if cls == 2 {
			pendingSpace = true
			i++
		} else {
			return "", false, -1, -1, false
		}
	}
	return body[:waveEnd], spaced, -1, -1, true
}

func splitCommentFast(raw string, lineOffset int) (string, string, bool, *errs.Error) {
	if len(raw) >= 64 && strings.IndexByte(raw, '\'') < 0 && strings.IndexByte(raw, '"') < 0 {
		hash := strings.IndexByte(raw, '#')
		if hash < 0 {
			return raw, "", false, nil
		}
		body := strings.TrimRight(raw[hash+1:], "\n\r")
		body = trimRightSpace(trimLeftSpace(body))
		return raw[:hash], body, true, nil
	}
	return scan.SplitComment(raw, lineOffset)
}

func parseNative(source string) (*Doc, *errs.Error) {
	doc := scan.NewDoc()
	var groups []openGroup
	var pending []string
	empty := false

	offset := 0
	srcLen := len(source)
	for offset < srcLen {
		nl := strings.IndexByte(source[offset:], '\n')
		var raw string
		if nl >= 0 {
			raw = source[offset : offset+nl+1]
		} else {
			raw = source[offset:]
		}
		lineOffset := offset
		offset += len(raw)

		code, comment, hasComment, err := splitCommentFast(raw, lineOffset)
		if err != nil {
			return nil, err
		}
		trimmedLeft := trimLeftSpace(code)
		trimmedStart := len(code) - len(trimmedLeft)
		line := trimRightSpace(trimmedLeft)
		if len(line) == 0 {
			if hasComment {
				pending = append(pending, comment)
			}
			continue
		}
		at := lineOffset + trimmedStart
		remark := scan.Remark{
			Leading:     pending,
			Trailing:    comment,
			HasTrailing: hasComment,
		}
		pending = nil

		if strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") {
			return nil, errs.New(at, "a .tgw comment starts with #")
		}
		if line[0] == '@' {
			if err := parseDirective(doc, &groups, &empty, line, at, remark); err != nil {
				return nil, err
			}
			continue
		}

		indent := int64(10)
		if len(groups) > 0 {
			indent = groups[len(groups)-1].x
		}
		if line == "---" {
			spacer := newLane(" ", scan.Body{Kind: scan.BodyNone}, indent)
			spacer.Leading = remark.Leading
			spacer.Trailing = remark.Trailing
			spacer.HasTrailing = remark.HasTrailing
			doc.Lanes = append(doc.Lanes, spacer)
			continue
		}

		colon := findOutsideColon(line)
		if colon < 0 {
			return nil, errs.New(at, "expected name: waveform (or an @directive)")
		}
		nameRaw := trimRightSpace(trimLeftSpace(line[:colon]))
		name := nameRaw
		if len(nameRaw) > 0 && (nameRaw[0] == '\'' || nameRaw[0] == '"') {
			var err *errs.Error
			name, err = scan.Text(nameRaw, at)
			if err != nil {
				return nil, err
			}
		}
		afterColon := colon + 1
		after := line[afterColon:]
		afterLeft := trimLeftSpace(after)
		bodyPad := len(after) - len(afterLeft)
		body := trimRightSpace(afterLeft)

		var laneBody scan.Body
		var dataStr string
		hasData := false
		var restParts string
		hasRest := false
		semiPos := -1

		if wave, spaced, arrowPos, sp, ok := scanUnquotedWaveBody(body); ok {
			semiPos = sp
			if semiPos >= 0 {
				restParts = body[semiPos+1:]
				hasRest = true
			}
			if arrowPos >= 0 {
				endPart0 := len(body)
				if semiPos >= 0 {
					endPart0 = semiPos
				}
				dataStr = trimRightSpace(body[arrowPos+2 : endPart0])
				hasData = true
			}
			if len(wave) == 0 {
				laneBody = scan.Body{Kind: scan.BodyNone}
			} else {
				compact := wave
				if spaced {
					compact = stripASCIIWhitespace(wave)
				}
				laneBody = scan.Body{Kind: scan.BodyWave, Text: compact}
			}
		} else {
			arrowPos, sp := findOutsideArrowOrSemi(body)
			semiPos = sp
			part0 := body
			if semiPos >= 0 {
				part0 = body[:semiPos]
				restParts = body[semiPos+1:]
				hasRest = true
			}

			part0Left := trimLeftSpace(part0)
			part0TrimStart := len(part0) - len(part0Left)
			part0Trimmed := trimRightSpace(part0Left)

			waveRaw := part0Trimmed
			if arrowPos >= 0 {
				rel := arrowPos - part0TrimStart
				if rel < 0 {
					rel = 0
				}
				waveRaw = part0Trimmed[:rel]
				dataStr = part0Trimmed[rel+2:]
				hasData = true
			}

			waveLeft := trimLeftSpace(waveRaw)
			wavePad := len(waveRaw) - len(waveLeft)
			wave := trimRightSpace(waveLeft)
			waveAt := at + afterColon + bodyPad + part0TrimStart + wavePad

			var err *errs.Error
			laneBody, err = parseLaneBody(wave, waveAt)
			if err != nil {
				return nil, err
			}
		}

		if name == "" {
			name = " "
		}
		lane := newLane(name, laneBody, indent)
		if hasData {
			toks, err := scan.Tokens(trimRightSpace(trimLeftSpace(dataStr)), at)
			if err != nil {
				return nil, err
			}
			if len(toks) > 0 {
				lane.Data = make([]string, len(toks))
				for i, tok := range toks {
					lane.Data[i] = tok.Text
				}
			}
		}

		if hasRest {
			if err := parseLaneOptions(&lane, restParts, line, at, at+afterColon+bodyPad+semiPos+1); err != nil {
				return nil, err
			}
		}

		lane.Leading = remark.Leading
		lane.Trailing = remark.Trailing
		lane.HasTrailing = remark.HasTrailing
		doc.Lanes = append(doc.Lanes, lane)
	}

	doc.Notes.End = pending
	if len(groups) > 0 {
		return nil, errs.New(groups[len(groups)-1].offset, "@group is missing @end")
	}
	if len(doc.Lanes) == 0 && !empty {
		return nil, errs.New(0, "at least one signal lane is required")
	}
	if empty && len(doc.Lanes) > 0 {
		return nil, errs.New(0, "@empty cannot be combined with signal lanes")
	}

	dx := float64(doc.XMin) / 2.0
	for _, capPtr := range []*scan.Cap{&doc.Head, &doc.Foot} {
		for _, tickPtr := range []*scan.Tick{&capPtr.Tick, &capPtr.Tock} {
			if tickPtr.Kind == scan.TickSeries {
				if math.Abs(tickPtr.Step-1.0) < 1e-9 && tickPtr.DP == 0 {
					tickPtr.Offset += dx
				}
			}
		}
	}
	return doc, nil
}

func parseDirective(doc *Doc, groups *[]openGroup, empty *bool, line string, at int, remark scan.Remark) *errs.Error {
	directive := line[1:]
	key := directive
	value := ""
	valueAt := at
	if sep := strings.IndexFunc(directive, unicode.IsSpace); sep >= 0 {
		key = directive[:sep]
		rawVal := directive[sep:]
		valLeft := strings.TrimLeftFunc(rawVal, unicode.IsSpace)
		value = strings.TrimRightFunc(valLeft, unicode.IsSpace)
		valueAt = at + 1 + sep + (len(rawVal) - len(valLeft))
	}

	switch key {
	case "wvf":
		if value != "" {
			return errs.New(at, "@wvf takes no arguments")
		}
		if doc.Notes.HasWvf {
			return errs.New(at, "duplicate @wvf")
		}
		doc.Notes.HasWvf = true
		doc.Notes.Wvf = remark
	case "empty":
		if value != "" {
			return errs.New(at, "@empty takes no arguments")
		}
		*empty = true
		doc.Notes.Empty = remark
	case "title":
		t, err := scan.Text(value, valueAt)
		if err != nil {
			return err
		}
		doc.Head.HasText = true
		doc.Head.Text = t
		doc.Notes.Title = remark
	case "footer":
		t, err := scan.Text(value, valueAt)
		if err != nil {
			return err
		}
		doc.Foot.HasText = true
		doc.Foot.Text = t
		doc.Notes.Footer = remark
	case "tick":
		tk, err := parseTick(value, valueAt)
		if err != nil {
			return err
		}
		doc.Head.Tick = tk
		doc.Notes.Tick = remark
	case "tock":
		tk, err := parseTick(value, valueAt)
		if err != nil {
			return err
		}
		doc.Head.Tock = tk
		doc.Notes.Tock = remark
	case "foot-tick":
		tk, err := parseTick(value, valueAt)
		if err != nil {
			return err
		}
		doc.Foot.Tick = tk
		doc.Notes.FootTick = remark
	case "foot-tock":
		tk, err := parseTick(value, valueAt)
		if err != nil {
			return err
		}
		doc.Foot.Tock = tk
		doc.Notes.FootTock = remark
	case "every":
		n, err := scan.Number(value, valueAt, -math.MaxFloat64, math.MaxFloat64)
		if err != nil {
			return err
		}
		doc.Head.Every = n
		doc.Notes.Every = remark
	case "foot-every":
		n, err := scan.Number(value, valueAt, -math.MaxFloat64, math.MaxFloat64)
		if err != nil {
			return err
		}
		doc.Foot.Every = n
		doc.Notes.FootEvery = remark
	case "scale":
		n, err := scan.Number(value, valueAt, 1.0, 100.0)
		if err != nil {
			return err
		}
		if math.Trunc(n) != n {
			return errs.New(valueAt, "@scale must be an integer from 1 to 100")
		}
		doc.HScale = int32(n)
		doc.Notes.Scale = remark
	case "bounds":
		parts, err := scan.Tokens(value, valueAt)
		if err != nil {
			return err
		}
		if len(parts) != 2 {
			return errs.New(valueAt, "@bounds needs two cycle numbers: @bounds 0 10")
		}
		lo, err := scan.Number(parts[0].Text, valueAt, -1e15, 1e15)
		if err != nil {
			return err
		}
		hi, err := scan.Number(parts[1].Text, valueAt, -1e15, 1e15)
		if err != nil {
			return err
		}
		if lo >= hi || math.Trunc(lo) != lo || math.Trunc(hi) != hi {
			return errs.New(valueAt, "@bounds needs increasing integer cycle numbers")
		}
		doc.XMin = int64(lo) * 2
		doc.XMaxCfg = int64(hi) * 2
		doc.Notes.Bounds = remark
	case "grid":
		switch value {
		case "on":
			doc.Marks = true
		case "off":
			doc.Marks = false
		default:
			return errs.New(valueAt, "@grid must be on or off")
		}
		doc.Notes.Grid = remark
	case "arc-font":
		n, err := scan.Number(value, valueAt, 0.0, 1e6)
		if err != nil {
			return err
		}
		if n == 0.0 {
			return errs.New(valueAt, "@arc-font must be positive")
		}
		doc.ArcFont = n
		doc.Notes.ArcFont = remark
	case "gaps":
		g, err := scan.Text(value, valueAt)
		if err != nil {
			return err
		}
		doc.HasGaps = true
		doc.Gaps = g
		doc.Notes.Gaps = remark
	case "edge":
		t, err := scan.Text(value, valueAt)
		if err != nil {
			return err
		}
		edge, err := scan.ParseEdge(t, valueAt)
		if err != nil {
			return err
		}
		edge.Leading = remark.Leading
		edge.Trailing = remark.Trailing
		edge.HasTrailing = remark.HasTrailing
		doc.Edges = append(doc.Edges, edge)
	case "group":
		if len(*groups) >= 64 {
			return errs.New(at, "group nesting exceeds 64 levels")
		}
		hasName := value != ""
		name := ""
		if hasName {
			var err *errs.Error
			name, err = scan.Text(value, valueAt)
			if err != nil {
				return err
			}
		}
		x := int64(10)
		if len(*groups) > 0 {
			x = (*groups)[len(*groups)-1].x
		}
		if hasName {
			x += 25
		} else {
			x += 10
		}
		*groups = append(*groups, openGroup{
			x:           x,
			start:       len(doc.Lanes),
			hasName:     hasName,
			name:        name,
			offset:      at,
			leading:     remark.Leading,
			trailing:    remark.Trailing,
			hasTrailing: remark.HasTrailing,
		})
	case "end":
		if value != "" {
			return errs.New(at, "@end takes no arguments")
		}
		if len(*groups) == 0 {
			return errs.New(at, "@end has no matching @group")
		}
		g := (*groups)[len(*groups)-1]
		*groups = (*groups)[:len(*groups)-1]
		doc.Groups = append(doc.Groups, scan.Group{
			X:              g.x,
			Y:              int64(g.start),
			Height:         int64(len(doc.Lanes) - g.start),
			HasName:        g.hasName,
			Name:           g.name,
			Leading:        g.leading,
			Trailing:       g.trailing,
			HasTrailing:    g.hasTrailing,
			EndLeading:     remark.Leading,
			EndTrailing:    remark.Trailing,
			HasEndTrailing: remark.HasTrailing,
		})
	default:
		return errs.Errorf(at, "unknown directive @%s", key)
	}
	return nil
}

func parseLaneBody(wave string, waveAt int) (scan.Body, *errs.Error) {
	if strings.HasPrefix(wave, "path ") {
		p, err := scan.Text(strings.TrimSpace(wave[5:]), waveAt)
		if err != nil {
			return scan.Body{}, err
		}
		return scan.Body{Kind: scan.BodyPath, Text: p}, nil
	}
	if wave == "" {
		return scan.Body{Kind: scan.BodyNone}, nil
	}
	if wave[0] == '\'' || wave[0] == '"' {
		compact, err := scan.Text(wave, waveAt)
		if err != nil {
			return scan.Body{}, err
		}
		spaced, err := validateWaveBytes(compact, waveAt, true)
		if err != nil {
			return scan.Body{}, err
		}
		if spaced {
			compact = stripASCIIWhitespace(compact)
		}
		return scan.Body{Kind: scan.BodyWave, Text: compact}, nil
	}
	spaced, err := validateWaveBytes(wave, waveAt, false)
	if err != nil {
		return scan.Body{}, err
	}
	compact := wave
	if spaced {
		compact = stripASCIIWhitespace(wave)
	}
	return scan.Body{Kind: scan.BodyWave, Text: compact}, nil
}

func stripASCIIWhitespace(s string) string {
	buf := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if waveClass[s[i]] != 2 {
			buf = append(buf, s[i])
		}
	}
	return string(buf)
}

func parseLaneOptions(lane *scan.Lane, rest, line string, at, restAt int) *errs.Error {
	var seen uint8
	cur := rest
	curAt := restAt
	for {
		semi := findOutsideSemi(cur)
		var seg string
		var next string
		hasNext := false
		if semi >= 0 {
			seg = cur[:semi]
			next = cur[semi+1:]
			hasNext = true
		} else {
			seg = cur
		}

		segLeft := strings.TrimLeftFunc(seg, unicode.IsSpace)
		option := strings.TrimRightFunc(segLeft, unicode.IsSpace)
		optionAt := curAt + (len(seg) - len(segLeft))

		eq := strings.IndexByte(option, '=')
		if eq < 0 {
			return errs.New(optionAt, "lane options use ; key=value")
		}
		keyPart := option[:eq]
		valPart := option[eq+1:]

		keyLeft := strings.TrimLeftFunc(keyPart, unicode.IsSpace)
		key := strings.TrimRightFunc(keyLeft, unicode.IsSpace)
		keyAt := optionAt + (len(keyPart) - len(keyLeft))

		valLeft := strings.TrimLeftFunc(valPart, unicode.IsSpace)
		val := strings.TrimRightFunc(valLeft, unicode.IsSpace)
		valAt := optionAt + eq + 1 + (len(valPart) - len(valLeft))
		if len(val) == 0 && len(valPart) == 0 {
			// Point to the end of the option when the value is missing.
			valAt = optionAt + len(option)
		}

		var bit uint8
		switch key {
		case "period":
			bit = 1
		case "phase":
			bit = 2
		case "node":
			bit = 4
		case "over":
			bit = 8
		case "under":
			bit = 16
		default:
			return errs.Errorf(keyAt, "unknown lane option %s", quoteDiagnosticString(key))
		}
		if seen&bit != 0 {
			return errs.Errorf(keyAt, "duplicate lane option %s", quoteDiagnosticString(key))
		}
		seen |= bit

		switch key {
		case "period":
			n, err := scan.Number(val, valAt, 0.0, 1e15)
			if err != nil {
				return err
			}
			if n == 0.0 {
				return errs.New(valAt, "period must be positive")
			}
			lane.Period = n
		case "phase":
			n, err := scan.Number(val, valAt, -1e15, 1e15)
			if err != nil {
				return err
			}
			lane.Phase = n
		case "node":
			t, err := scan.Text(val, valAt)
			if err != nil {
				return err
			}
			lane.HasNode = true
			lane.Node = t
			lane.NodeAt = valAt
		case "over":
			t, err := scan.Text(val, valAt)
			if err != nil {
				return err
			}
			lane.HasOver = true
			lane.Over = t
		case "under":
			t, err := scan.Text(val, valAt)
			if err != nil {
				return err
			}
			lane.HasUnder = true
			lane.Under = t
		}

		if !hasNext {
			break
		}
		curAt += semi + 1
		cur = next
	}
	_ = line
	_ = at
	return nil
}

func newLane(name string, body scan.Body, indent int64) scan.Lane {
	return scan.Lane{
		Name:   name,
		Body:   body,
		Period: 1.0,
		Indent: indent,
	}
}

func parseTick(s string, at int) (scan.Tick, *errs.Error) {
	if s == "off" {
		return scan.Tick{Kind: scan.TickOff}, nil
	}
	parts, err := scan.Tokens(s, at)
	if err != nil {
		return scan.Tick{}, err
	}
	if len(parts) == 0 {
		return scan.Tick{}, errs.New(at, "tick needs a start [step], quoted labels, or off")
	}
	if len(s) > 0 && (s[0] == '\'' || s[0] == '"') {
		labels := make([]string, len(parts))
		for i, p := range parts {
			labels[i] = p.Text
		}
		return scan.Tick{
			Kind:   scan.TickLabels,
			Labels: labels,
		}, nil
	}
	if len(parts) > 2 {
		return scan.Tick{}, errs.New(at, "tick needs start [step]; quote values for explicit labels")
	}
	offset, err := scan.Number(parts[0].Text, at, -math.MaxFloat64, math.MaxFloat64)
	if err != nil {
		return scan.Tick{}, err
	}
	step := 1.0
	precStr := parts[0].Text
	if len(parts) == 2 {
		step, err = scan.Number(parts[1].Text, at, -math.MaxFloat64, math.MaxFloat64)
		if err != nil {
			return scan.Tick{}, err
		}
		precStr = parts[1].Text
	}
	dp := tickPrecision(precStr)
	return scan.Tick{
		Kind:   scan.TickSeries,
		Offset: offset,
		Step:   step,
		DP:     dp,
		Fixed:  len(parts) == 2 || dp > 0,
	}, nil
}

func tickPrecision(s string) int {
	m := s
	e := "0"
	if idx := strings.IndexAny(s, "eE"); idx >= 0 {
		m = s[:idx]
		e = s[idx+1:]
	}
	var fracLen int64
	if dot := strings.IndexByte(m, '.'); dot >= 0 {
		fracLen = int64(len(m) - dot - 1)
	}
	exp, err := strconv.ParseInt(e, 10, 64)
	if err != nil {
		exp = 0
	}
	dp := satSub64(fracLen, exp)
	if dp < 0 {
		return 0
	}
	if dp > 15 {
		return 15
	}
	return int(dp)
}

func satSub64(a, b int64) int64 {
	if b < 0 && a > math.MaxInt64+b {
		return math.MaxInt64
	}
	if b > 0 && a < math.MinInt64+b {
		return math.MinInt64
	}
	return a - b
}

func validateWaveBytes(full string, waveAt int, quoted bool) (bool, *errs.Error) {
	spaced := false
	i := 0
	n := len(full)
	for i+8 <= n {
		word := readU64LE(full[i:])
		if word == dots8 || scan.Is8Digits(word) {
			i += 8
			continue
		}
		end := i + 8
		for i < end {
			cls := waveClass[full[i]]
			if cls == 1 {
				i++
			} else if cls == 2 {
				spaced = true
				i++
			} else {
				return false, waveSymErr(full, i, waveAt, quoted)
			}
		}
	}
	for i < n {
		cls := waveClass[full[i]]
		if cls == 1 {
			i++
		} else if cls == 2 {
			spaced = true
			i++
		} else {
			return false, waveSymErr(full, i, waveAt, quoted)
		}
	}
	return spaced, nil
}

func waveSymErr(full string, i, waveAt int, quoted bool) *errs.Error {
	c, _ := utf8.DecodeRuneInString(full[i:])
	offset := waveAt + i
	if quoted {
		offset = waveAt
	}
	return errs.Errorf(offset, "unknown wave symbol %s; expected %s", quoteDiagnosticRune(c), waveSymbols).With("wave.invalid_symbol", "Use a listed wave symbol. Put bus labels after =>.")
}

func quoteDiagnosticRune(r rune) string {
	var b strings.Builder
	b.WriteByte('\'')
	writeDiagnosticRune(&b, r, true)
	b.WriteByte('\'')
	return b.String()
}

func quoteDiagnosticString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		writeDiagnosticRune(&b, r, false)
	}
	b.WriteByte('"')
	return b.String()
}

func writeDiagnosticRune(b *strings.Builder, r rune, singleQuote bool) {
	switch r {
	case '\t':
		b.WriteString(`\t`)
	case '\r':
		b.WriteString(`\r`)
	case '\n':
		b.WriteString(`\n`)
	case '\\':
		b.WriteString(`\\`)
	case '\'':
		if singleQuote {
			b.WriteString(`\'`)
		} else {
			b.WriteByte('\'')
		}
	case '"':
		if !singleQuote {
			b.WriteString(`\"`)
		} else {
			b.WriteByte('"')
		}
	case '\x00':
		b.WriteString(`\0`)
	default:
		if r >= 0x20 && r <= 0x7e {
			b.WriteByte(byte(r))
		} else if unicode.IsPrint(r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(b, `\u{%x}`, r)
		}
	}
}

func findOutsideColon(s string) int {
	brackets := 0
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		b := s[i]
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			if b == '\\' {
				escaped = true
			} else if b == quote {
				quote = 0
			}
		} else if b == ':' && brackets == 0 {
			return i
		} else if b == '\'' || b == '"' {
			quote = b
		} else if b == '[' {
			brackets++
		} else if b == ']' && brackets > 0 {
			brackets--
		}
	}
	return -1
}

func findOutsideSemi(s string) int {
	n := len(s)
	var quote byte
	escaped := false
	i := 0
	for i < n {
		if quote == 0 && i+8 <= n {
			word := readU64LE(s[i:])
			if word == dots8 || scan.Is8Digits(word) {
				i += 8
				continue
			}
		}
		b := s[i]
		if escaped {
			escaped = false
		} else if quote != 0 {
			if b == '\\' {
				escaped = true
			} else if b == quote {
				quote = 0
			}
		} else if b == ';' {
			return i
		} else if b == '\'' || b == '"' {
			quote = b
		}
		i++
	}
	return -1
}

func findOutsideArrowOrSemi(s string) (arrow, semi int) {
	arrow = -1
	semi = -1
	n := len(s)
	var quote byte
	escaped := false
	i := 0
	for i < n {
		if quote == 0 && i+8 <= n {
			word := readU64LE(s[i:])
			if word == dots8 || scan.Is8Digits(word) {
				i += 8
				continue
			}
		}
		b := s[i]
		if escaped {
			escaped = false
		} else if quote != 0 {
			if b == '\\' {
				escaped = true
			} else if b == quote {
				quote = 0
			}
		} else if b == ';' {
			return arrow, i
		} else if arrow < 0 && b == '=' && i+1 < n && s[i+1] == '>' {
			arrow = i
			i++
		} else if b == '\'' || b == '"' {
			quote = b
		}
		i++
	}
	return arrow, -1
}
