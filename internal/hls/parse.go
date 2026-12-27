// Package hls parses, formats, lays out, and emits SVG for line-oriented
// high-level synthesis (HLS) schedules.
package hls

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
)

const (
	maxCycles uint32 = 64
	maxStarts int    = 32
	maxOps    int    = 256
)

// Kind identifies an arithmetic operator in an HLS schedule.
type Kind uint8

const (
	KindAdd Kind = iota
	KindSub
	KindMul
	KindDiv
)

// Symbol returns the source operator character (+, -, *, /).
func (k Kind) Symbol() byte {
	switch k {
	case KindAdd:
		return '+'
	case KindSub:
		return '-'
	case KindMul:
		return '*'
	case KindDiv:
		return '/'
	default:
		return '?'
	}
}

// Operand represents either a named value or an integer constant.
type Operand struct {
	IsConst bool
	Name    string
	Const   int64
}

// OperandName returns the operand's signal name and true if it is a named
// operand, or ("", false) if it is a constant.
func OperandName(op Operand) (string, bool) {
	if op.IsConst {
		return "", false
	}
	return op.Name, true
}

// Op is one scheduled arithmetic operation.
type Op struct {
	Kind        Kind
	Left        Operand
	Right       Operand
	Result      string
	Latency     uint32
	Cycle       uint32
	At          int
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// Cycle records an explicit cycle header line and its attached comments.
type Cycle struct {
	Index       uint32
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// Notes preserves comments attached to schedule-level directives and EOF.
type Notes struct {
	HLS    scan.Remark
	Title  scan.Remark
	Footer scan.Remark
	End    []string
}

// Schedule is a parsed HLS schedule.
type Schedule struct {
	Title      string
	HasTitle   bool
	Footer     string
	HasFooter  bool
	Notes      Notes
	Cycles     []Cycle
	Ops        []Op
	CycleCount uint32
}

// Parse parses a line-oriented HLS schedule starting with @hls.
func Parse(source string) (*Schedule, *errs.Error) {
	normalized, base := scan.StripBOM(source)
	shiftErr := func(e *errs.Error) *errs.Error {
		if e != nil {
			e.Offset += base
		}
		return e
	}

	lines, err := scan.RawLines(normalized)
	if err != nil {
		return nil, shiftErr(err)
	}
	if len(lines) == 0 {
		return nil, errs.New(base, "@hls takes no arguments")
	}
	first := lines[0]
	if first.Indent != 0 || !isHLS(first.Text) {
		return nil, errs.New(base+first.At, "an HLS schedule starts with @hls")
	}
	if first.Text != "@hls" {
		return nil, errs.New(base+first.At, "@hls takes no arguments")
	}

	schedule := &Schedule{
		Notes: Notes{
			HLS: scan.Remark{
				Leading:     first.Leading,
				Trailing:    first.Trailing,
				HasTrailing: first.HasTrailing,
			},
		},
	}

	var current uint32
	hasCurrent := false
	startedInCycle := 0

	for _, line := range lines[1:] {
		if len(line.Text) == 0 {
			schedule.Notes.End = line.Leading
			break
		}
		if line.Indent == 0 {
			if directive, ok := strings.CutPrefix(line.Text, "@"); ok {
				if len(schedule.Ops) > 0 || len(schedule.Cycles) > 0 {
					return nil, errs.New(base+line.At, "directives belong before the cycles")
				}
				if err := applyDirective(schedule, directive, line); err != nil {
					return nil, shiftErr(err)
				}
				continue
			}
			cycle, err := parseCycle(line.Text, line.At)
			if err != nil {
				return nil, shiftErr(err)
			}
			if len(schedule.Cycles) > 0 && cycle <= schedule.Cycles[len(schedule.Cycles)-1].Index {
				return nil, errs.New(base+line.At, "cycle numbers must increase")
			}
			if cycle >= maxCycles {
				return nil, errs.New(base+line.At, "schedule exceeds 64 cycles")
			}
			schedule.Cycles = append(schedule.Cycles, Cycle{
				Index:       cycle,
				Leading:     line.Leading,
				Trailing:    line.Trailing,
				HasTrailing: line.HasTrailing,
			})
			current = cycle
			hasCurrent = true
			startedInCycle = 0
			continue
		}

		if looksLikeCycle(line.Text) {
			return nil, errs.New(base+line.At, "a cycle header starts at column 0")
		}
		if !hasCurrent {
			return nil, errs.New(base+line.At, "an operator belongs to a cycle")
		}
		if len(schedule.Ops) == maxOps {
			return nil, errs.New(base+line.At, "schedule exceeds 256 operators")
		}
		if startedInCycle == maxStarts {
			return nil, errs.New(base+line.At, "cycle exceeds 32 operators")
		}
		op, err := parseOp(line.Text, line.At, schedule.Ops)
		if err != nil {
			return nil, shiftErr(err)
		}
		op.Cycle = current
		op.Leading = line.Leading
		op.Trailing = line.Trailing
		op.HasTrailing = line.HasTrailing
		if op.Latency > maxCycles-op.Cycle {
			return nil, errs.New(base+op.At, "schedule exceeds 64 cycles")
		}
		schedule.Ops = append(schedule.Ops, op)
		startedInCycle++
	}

	if err := resolve(schedule); err != nil {
		return nil, shiftErr(err)
	}

	var maxCycle uint32
	for _, cycle := range schedule.Cycles {
		if cycle.Index+1 > maxCycle {
			maxCycle = cycle.Index + 1
		}
	}
	for _, op := range schedule.Ops {
		if op.Cycle+op.Latency > maxCycle {
			maxCycle = op.Cycle + op.Latency
		}
	}
	schedule.CycleCount = maxCycle
	if schedule.CycleCount > maxCycles {
		return nil, errs.New(base, "schedule exceeds 64 cycles")
	}
	return schedule, nil
}

func looksLikeCycle(text string) bool {
	body, ok := strings.CutSuffix(text, ":")
	if !ok || len(body) == 0 {
		return false
	}
	for i := 0; i < len(body); i++ {
		if body[i] < '0' || body[i] > '9' {
			return false
		}
	}
	return true
}

func isHLS(text string) bool {
	rest, ok := strings.CutPrefix(text, "@hls")
	if !ok {
		return false
	}
	if len(rest) == 0 {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsSpace(r)
}

func applyDirective(schedule *Schedule, directive string, line scan.RawLine) *errs.Error {
	key, value := directive, ""
	for i, r := range directive {
		if unicode.IsSpace(r) {
			key = directive[:i]
			value = directive[i+utf8.RuneLen(r):]
			break
		}
	}
	value = strings.TrimSpace(value)
	valueAt := line.At + len(line.Text) - len(value)
	remark := scan.Remark{
		Leading:     line.Leading,
		Trailing:    line.Trailing,
		HasTrailing: line.HasTrailing,
	}
	switch key {
	case "hls":
		return errs.New(line.At, "@hls is already started")
	case "title":
		if schedule.HasTitle {
			return errs.New(line.At, "duplicate @title")
		}
		var title string
		if len(value) > 0 {
			var err *errs.Error
			title, err = scan.Text(value, valueAt)
			if err != nil {
				return err
			}
		}
		schedule.HasTitle = true
		schedule.Title = title
		schedule.Notes.Title = remark
		return nil
	case "footer":
		if schedule.HasFooter {
			return errs.New(line.At, "duplicate @footer")
		}
		var footer string
		if len(value) > 0 {
			var err *errs.Error
			footer, err = scan.Text(value, valueAt)
			if err != nil {
				return err
			}
		}
		schedule.HasFooter = true
		schedule.Footer = footer
		schedule.Notes.Footer = remark
		return nil
	case "end", "asm":
		return errs.Errorf(line.At, "@%s is not used in an HLS schedule", key)
	default:
		return errs.Errorf(line.At, "unknown directive @%s", key)
	}
}

func parseCycle(text string, at int) (uint32, *errs.Error) {
	body, ok := strings.CutSuffix(text, ":")
	if !ok || len(body) == 0 {
		return 0, errs.New(at, "expected a cycle number followed by ':'")
	}
	for i := 0; i < len(body); i++ {
		if body[i] < '0' || body[i] > '9' {
			return 0, errs.New(at, "expected a cycle number followed by ':'")
		}
	}
	if len(body) > 1 && body[0] == '0' {
		return 0, errs.New(at, "cycle numbers do not have leading zeros")
	}
	v, err := strconv.ParseUint(body, 10, 32)
	if err != nil {
		return 0, errs.New(at, "schedule exceeds 64 cycles")
	}
	return uint32(v), nil
}

func parseOp(text string, at int, earlier []Op) (Op, *errs.Error) {
	symbol, after := utf8.DecodeRuneInString(text)
	if len(text) == 0 {
		symbol = ' '
		after = 0
	}
	var kind Kind
	switch symbol {
	case '+':
		kind = KindAdd
	case '-':
		kind = KindSub
	case '*':
		kind = KindMul
	case '/':
		kind = KindDiv
	default:
		return Op{}, errs.Errorf(at, "unknown operator \"%s\"; operators are +, -, *, /", string(symbol))
	}

	rest := text[after:]
	if len(rest) == 0 {
		return Op{}, errs.New(at, "operator needs two operands and a result")
	}
	firstWS, _ := utf8.DecodeRuneInString(rest)
	if !unicode.IsSpace(firstWS) {
		return Op{}, errs.New(at, "operator needs two operands and a result")
	}

	rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
	restAt := at + len(text) - len(rest)
	parts, err := scan.Tokens(rest, restAt)
	if err != nil {
		return Op{}, err
	}
	if len(parts) != 4 && len(parts) != 5 {
		return Op{}, errs.New(at, "operator needs two operands and a result")
	}
	if parts[2].Text != "->" {
		return Op{}, errs.New(at, "expected -> before the result")
	}

	left, err := parseOperand(parts[0], restAt, earlier)
	if err != nil {
		return Op{}, err
	}
	right, err := parseOperand(parts[1], restAt, earlier)
	if err != nil {
		return Op{}, err
	}
	result, err := parseResultName(parts[3], at)
	if err != nil {
		return Op{}, err
	}
	var latency uint32 = 1
	if len(parts) == 5 {
		latency, err = parseLatency(parts[4].Text, at)
		if err != nil {
			return Op{}, err
		}
	}
	return Op{
		Kind:    kind,
		Left:    left,
		Right:   right,
		Result:  result,
		Latency: latency,
		At:      at,
	}, nil
}

func parseOperand(tok scan.Token, at int, earlier []Op) (Operand, *errs.Error) {
	token := tok.Text
	if !tok.Quoted && (token == "->" || strings.HasPrefix(token, "!") ||
		token == "+" || token == "-" || token == "*" || token == "/") {
		return Operand{}, errs.Errorf(at, "unknown operand \"%s\"; results are %s", token, nameList(earlier))
	}
	if !tok.Quoted {
		if value, ok := parseConst(token); ok {
			return Operand{IsConst: true, Const: value}, nil
		}
	}
	if len(token) == 0 {
		return Operand{}, errs.New(at, "operand needs a name")
	}
	return Operand{Name: token}, nil
}

func parseResultName(tok scan.Token, at int) (string, *errs.Error) {
	token := tok.Text
	if len(token) == 0 || (!tok.Quoted && (token == "->" || strings.HasPrefix(token, "!"))) {
		return "", errs.New(at, "result needs a name")
	}
	return token, nil
}

func parseConst(token string) (int64, bool) {
	digits := strings.TrimPrefix(token, "-")
	if len(digits) == 0 {
		return 0, false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	if len(digits) > 1 && digits[0] == '0' {
		return 0, false
	}
	v, err := strconv.ParseInt(token, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseLatency(token string, at int) (uint32, *errs.Error) {
	body, ok := strings.CutPrefix(token, "!")
	if !ok {
		return 0, errs.New(at, "expected !N latency or the end of the operator")
	}
	if len(body) == 0 || body == "0" {
		return 0, errs.New(at, "latency must be a positive integer")
	}
	for i := 0; i < len(body); i++ {
		if body[i] < '0' || body[i] > '9' {
			return 0, errs.New(at, "latency must be a positive integer")
		}
	}
	if len(body) > 1 && body[0] == '0' {
		return 0, errs.New(at, "latency must be a positive integer")
	}
	v, err := strconv.ParseUint(body, 10, 32)
	if err != nil {
		return 0, errs.New(at, "latency must be a positive integer")
	}
	return uint32(v), nil
}

func resolve(schedule *Schedule) *errs.Error {
	ready := make(map[string]uint32, len(schedule.Ops))
	for index, op := range schedule.Ops {
		if _, exists := ready[op.Result]; exists {
			return errs.Errorf(op.At, "duplicate result \"%s\"", op.Result)
		}
		for _, operand := range [2]Operand{op.Left, op.Right} {
			name, ok := OperandName(operand)
			if !ok {
				continue
			}
			readyAt, knownReady := ready[name]
			var notReady bool
			if knownReady {
				notReady = readyAt > op.Cycle
			} else {
				notReady = name == op.Result
			}
			if notReady {
				known := nameList(schedule.Ops[:index])
				cycle := op.Cycle + op.Latency
				if knownReady {
					cycle = readyAt
				}
				return errs.Errorf(op.At, "result \"%s\" is not ready until cycle %d; results are %s", name, cycle, known).With("hls.not_ready", "Read the result in a separate operation at or after the indicated cycle.")
			}
		}
		ready[op.Result] = op.Cycle + op.Latency
	}
	return nil
}

func nameList(ops []Op) string {
	if len(ops) == 0 {
		return "none"
	}
	var b strings.Builder
	for i, op := range ops {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(op.Result)
	}
	return b.String()
}

// Format returns the canonical .tgw source representation of schedule,
// preserving comments and extending cycle headers through CycleCount.
func Format(schedule *Schedule) string {
	if schedule == nil {
		return ""
	}
	var out strings.Builder
	est := 32 + len(schedule.Title) + len(schedule.Footer) + int(schedule.CycleCount)*8 + len(schedule.Ops)*24
	out.Grow(est)
	writeComments(&out, schedule.Notes.HLS.Leading)
	out.WriteString("@hls")
	writeTrailing(&out, schedule.Notes.HLS.Trailing, schedule.Notes.HLS.HasTrailing)
	out.WriteByte('\n')
	if schedule.HasTitle {
		writeDirective(&out, schedule.Notes.Title, "title", schedule.Title)
	}
	if schedule.HasFooter {
		writeDirective(&out, schedule.Notes.Footer, "footer", schedule.Footer)
	}
	if schedule.CycleCount > 0 {
		out.WriteByte('\n')
	}
	var numArr [24]byte
	cycleIdx := 0
	opIdx := 0
	for cycle := uint32(0); cycle < schedule.CycleCount; cycle++ {
		for cycleIdx < len(schedule.Cycles) && schedule.Cycles[cycleIdx].Index < cycle {
			cycleIdx++
		}
		if cycleIdx < len(schedule.Cycles) && schedule.Cycles[cycleIdx].Index == cycle {
			header := &schedule.Cycles[cycleIdx]
			cycleIdx++
			writeComments(&out, header.Leading)
			out.Write(strconv.AppendUint(numArr[:0], uint64(cycle), 10))
			out.WriteByte(':')
			writeTrailing(&out, header.Trailing, header.HasTrailing)
			out.WriteByte('\n')
		} else {
			out.Write(strconv.AppendUint(numArr[:0], uint64(cycle), 10))
			out.WriteString(":\n")
		}
		for opIdx < len(schedule.Ops) && schedule.Ops[opIdx].Cycle < cycle {
			opIdx++
		}
		for opIdx < len(schedule.Ops) && schedule.Ops[opIdx].Cycle == cycle {
			op := &schedule.Ops[opIdx]
			opIdx++
			writeComments(&out, op.Leading)
			out.WriteString("  ")
			out.WriteByte(op.Kind.Symbol())
			out.WriteByte(' ')
			writeOperand(&out, op.Left)
			out.WriteByte(' ')
			writeOperand(&out, op.Right)
			out.WriteString(" -> ")
			writeResult(&out, op.Result)
			if op.Latency != 1 {
				out.WriteString(" !")
				out.Write(strconv.AppendUint(numArr[:0], uint64(op.Latency), 10))
			}
			writeTrailing(&out, op.Trailing, op.HasTrailing)
			out.WriteByte('\n')
		}
	}
	writeComments(&out, schedule.Notes.End)
	return out.String()
}

func writeDirective(out *strings.Builder, remark scan.Remark, key, value string) {
	writeComments(out, remark.Leading)
	out.WriteByte('@')
	out.WriteString(key)
	if len(value) > 0 {
		out.WriteByte(' ')
		writePhrase(out, value)
	}
	writeTrailing(out, remark.Trailing, remark.HasTrailing)
	out.WriteByte('\n')
}

func writeOperand(out *strings.Builder, op Operand) {
	if op.IsConst {
		var numArr [24]byte
		out.Write(strconv.AppendInt(numArr[:0], op.Const, 10))
		return
	}
	writeResult(out, op.Name)
}

func writeResult(out *strings.Builder, name string) {
	if nameNeedsQuotes(name) {
		writeQuoted(out, name)
	} else {
		out.WriteString(name)
	}
}

func nameNeedsQuotes(name string) bool {
	if len(name) == 0 || name == "-" {
		return true
	}
	if _, ok := parseConst(name); ok {
		return true
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
		switch r {
		case '#', '"', '\'', '\\', '+', '*', '/', '!', '>', '@':
			return true
		}
	}
	return false
}

func writePhrase(out *strings.Builder, text string) {
	if len(text) == 0 || strings.TrimSpace(text) != text {
		writeQuoted(out, text)
		return
	}
	for _, r := range text {
		if unicode.IsControl(r) || r == '#' || r == '"' || r == '\'' || r == '\\' {
			writeQuoted(out, text)
			return
		}
	}
	out.WriteString(text)
}

func writeQuoted(out *strings.Builder, value string) {
	const hexDigits = "0123456789abcdef"
	out.WriteByte('"')
	for _, r := range value {
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r >= 0 && r <= 0x1f {
				out.WriteString(`\u00`)
				out.WriteByte(hexDigits[(r>>4)&0xf])
				out.WriteByte(hexDigits[r&0xf])
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
}

func writeComments(out *strings.Builder, comments []string) {
	for _, comment := range comments {
		out.WriteByte('#')
		if len(comment) > 0 {
			out.WriteByte(' ')
			out.WriteString(comment)
		}
		out.WriteByte('\n')
	}
}

func writeTrailing(out *strings.Builder, trailing string, hasTrailing bool) {
	if hasTrailing {
		out.WriteString(" #")
		if len(trailing) > 0 {
			out.WriteByte(' ')
			out.WriteString(trailing)
		}
	}
}
