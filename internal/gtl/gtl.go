// Package gtl implements line-oriented gate netlist parsing, layout,
// canonical .tgw formatting, and SVG emission.
package gtl

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
	"github.com/eaSyMaxSU/TheGreatWave/internal/svgw"
)

const (
	maxGates  = 256
	maxDepth  = 64
	maxPorts  = 8
	kindsList = "and, or, not, nand, nor, xor, xnor, mux"
)

// Kind identifies a gate primitive in a GTL netlist.
type Kind uint8

const (
	KindAnd Kind = iota
	KindOr
	KindNot
	KindNand
	KindNor
	KindXor
	KindXnor
	KindMux
)

func parseKind(name string) (Kind, bool) {
	switch name {
	case "and":
		return KindAnd, true
	case "or":
		return KindOr, true
	case "not":
		return KindNot, true
	case "nand":
		return KindNand, true
	case "nor":
		return KindNor, true
	case "xor":
		return KindXor, true
	case "xnor":
		return KindXnor, true
	case "mux":
		return KindMux, true
	default:
		return 0, false
	}
}

// Name returns the lowercase .tgw keyword for the gate kind.
func (k Kind) Name() string {
	switch k {
	case KindAnd:
		return "and"
	case KindOr:
		return "or"
	case KindNot:
		return "not"
	case KindNand:
		return "nand"
	case KindNor:
		return "nor"
	case KindXor:
		return "xor"
	case KindXnor:
		return "xnor"
	case KindMux:
		return "mux"
	default:
		return ""
	}
}

// Label returns the uppercase symbol label rendered inside the gate body.
func (k Kind) Label() string {
	switch k {
	case KindAnd:
		return "AND"
	case KindOr:
		return "OR"
	case KindNot:
		return "NOT"
	case KindNand:
		return "NAND"
	case KindNor:
		return "NOR"
	case KindXor:
		return "XOR"
	case KindXnor:
		return "XNOR"
	case KindMux:
		return "MUX"
	default:
		return ""
	}
}

// InputCount returns the legal number of inputs for this gate kind.
func (k Kind) InputCount() int {
	switch k {
	case KindNot:
		return 1
	case KindMux:
		return 3
	default:
		return 2
	}
}

// OutputCount returns the legal number of outputs for this gate kind.
func (k Kind) OutputCount() int {
	return 1
}

// Invert reports whether the gate carries an output inversion bubble.
func (k Kind) Invert() bool {
	return k == KindNot || k == KindNand || k == KindNor || k == KindXnor
}

// Operand is a gate input: either a named net or an integer tie-off constant.
type Operand struct {
	Name    string
	Const   int64
	IsConst bool
}

func operandName(op Operand) (string, bool) {
	if op.IsConst {
		return "", false
	}
	return op.Name, true
}

// Gate represents one parsed gate statement and its assigned logic column.
type Gate struct {
	Kind        Kind
	Inputs      []Operand
	Outputs     []string
	Column      uint32
	At          int
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// Notes preserves comments attached to GTL directives and trailing file comments.
type Notes struct {
	Gtl    scan.Remark
	Title  scan.Remark
	Footer scan.Remark
	End    []string
}

// Netlist is the parsed representation of a @gtl gate netlist.
type Netlist struct {
	HasTitle  bool
	Title     string
	HasFooter bool
	Footer    string
	Notes     Notes
	Gates     []Gate
}

// Parse parses a @gtl gate netlist from source.
func Parse(source string) (*Netlist, *errs.Error) {
	normalized, offsetBase := scan.StripBOM(source)
	lines, err := scan.RawLines(normalized)
	if err != nil {
		err.Offset += offsetBase
		return nil, err
	}
	if len(lines) == 0 {
		return nil, errs.New(offsetBase, "@gtl takes no arguments")
	}
	first := lines[0]
	if !isGTL(first.Text) {
		return nil, errs.New(first.At+offsetBase, "a gate netlist starts with @gtl")
	}
	if first.Text != "@gtl" {
		return nil, errs.New(first.At+offsetBase, "@gtl takes no arguments")
	}
	net := &Netlist{
		Notes: Notes{
			Gtl: scan.Remark{
				Leading:     first.Leading,
				Trailing:    first.Trailing,
				HasTrailing: first.HasTrailing,
			},
		},
	}
	for _, line := range lines[1:] {
		if line.Text == "" {
			net.Notes.End = line.Leading
			break
		}
		if strings.HasPrefix(line.Text, "@") {
			if len(net.Gates) > 0 {
				return nil, errs.New(line.At+offsetBase, "directives belong before the gates")
			}
			if err := applyDirective(net, line.Text[1:], line); err != nil {
				err.Offset += offsetBase
				return nil, err
			}
			continue
		}
		if len(net.Gates) == maxGates {
			return nil, errs.New(line.At+offsetBase, "netlist exceeds 256 gates")
		}
		gate, err := parseGate(line)
		if err != nil {
			err.Offset += offsetBase
			return nil, err
		}
		gate.Leading = line.Leading
		gate.Trailing = line.Trailing
		gate.HasTrailing = line.HasTrailing
		net.Gates = append(net.Gates, gate)
	}
	if err := assignColumns(net.Gates); err != nil {
		err.Offset += offsetBase
		return nil, err
	}
	return net, nil
}

func isGTL(text string) bool {
	rest, ok := strings.CutPrefix(text, "@gtl")
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsSpace(r)
}

func splitOnceWhitespace(s string) (string, string, bool) {
	for i, r := range s {
		if unicode.IsSpace(r) {
			return s[:i], s[i+utf8.RuneLen(r):], true
		}
	}
	return s, "", false
}

func applyDirective(net *Netlist, directive string, line scan.RawLine) *errs.Error {
	key, rawVal, _ := splitOnceWhitespace(directive)
	value := strings.TrimSpace(rawVal)
	valueAt := line.At + len(line.Text) - len(value)
	switch key {
	case "gtl":
		return errs.New(line.At, "duplicate @gtl")
	case "title":
		if net.HasTitle {
			return errs.New(line.At, "duplicate @title")
		}
		var title string
		if value != "" {
			var err *errs.Error
			title, err = scan.Text(value, valueAt)
			if err != nil {
				return err
			}
		}
		net.HasTitle = true
		net.Title = title
		net.Notes.Title = scan.Remark{
			Leading:     line.Leading,
			Trailing:    line.Trailing,
			HasTrailing: line.HasTrailing,
		}
		return nil
	case "footer":
		if net.HasFooter {
			return errs.New(line.At, "duplicate @footer")
		}
		var footer string
		if value != "" {
			var err *errs.Error
			footer, err = scan.Text(value, valueAt)
			if err != nil {
				return err
			}
		}
		net.HasFooter = true
		net.Footer = footer
		net.Notes.Footer = scan.Remark{
			Leading:     line.Leading,
			Trailing:    line.Trailing,
			HasTrailing: line.HasTrailing,
		}
		return nil
	case "end", "asm", "hls", "wvf":
		return errs.Errorf(line.At, "@%s is not used in a gate netlist", key)
	default:
		return errs.Errorf(line.At, "unknown directive @%s", key)
	}
}

func parseGate(line scan.RawLine) (Gate, *errs.Error) {
	parts, err := scan.Tokens(line.Text, line.At)
	if err != nil {
		return Gate{}, err
	}
	if len(parts) == 0 {
		return Gate{}, errs.New(line.At, "a gate needs a kind, inputs, ->, and an output")
	}
	kind, ok := parseKind(parts[0].Text)
	if !ok {
		return Gate{}, errs.Errorf(line.At, "unknown gate \"%s\"; gates are %s", parts[0].Text, kindsList)
	}
	arrow := -1
	for i, part := range parts {
		if part.Text == "->" {
			arrow = i
			break
		}
	}
	if arrow <= 0 {
		return Gate{}, errs.New(line.At, "a gate needs a kind, inputs, ->, and an output")
	}
	inputs := parts[1:arrow]
	outputs := parts[arrow+1:]
	if len(inputs) > maxPorts {
		return Gate{}, errs.New(line.At, "a gate exceeds 8 inputs")
	}
	if len(outputs) > maxPorts {
		return Gate{}, errs.New(line.At, "a gate exceeds 8 outputs")
	}
	if len(inputs) != kind.InputCount() {
		return Gate{}, errs.Errorf(line.At, "%s takes %s", kind.Name(), countPhrase(kind.InputCount(), "input"))
	}
	if len(outputs) != kind.OutputCount() {
		return Gate{}, errs.Errorf(line.At, "%s takes %s", kind.Name(), countPhrase(kind.OutputCount(), "output"))
	}
	gateInputs := make([]Operand, 0, len(inputs))
	for _, tok := range inputs {
		gateInputs = append(gateInputs, parseOperand(tok.Text, tok.Quoted))
	}
	gateOutputs := make([]string, 0, len(outputs))
	for _, tok := range outputs {
		if tok.Text == "" {
			return Gate{}, errs.New(line.At, "result needs a name")
		}
		if !tok.Quoted && tok.Text == "->" {
			return Gate{}, errs.New(line.At, "result needs a name")
		}
		gateOutputs = append(gateOutputs, tok.Text)
	}
	return Gate{
		Kind:    kind,
		Inputs:  gateInputs,
		Outputs: gateOutputs,
		At:      line.At,
	}, nil
}

func countPhrase(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func parseOperand(token string, quoted bool) Operand {
	if !quoted {
		if value, ok := parseConst(token); ok {
			return Operand{Const: value, IsConst: true}
		}
	}
	return Operand{Name: token}
}

func parseConst(token string) (int64, bool) {
	digits := strings.TrimPrefix(token, "-")
	if digits == "" {
		return 0, false
	}
	for i := 0; i < len(digits); i++ {
		b := digits[i]
		if b < '0' || b > '9' {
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

func assignColumns(gates []Gate) *errs.Error {
	writers := make(map[string]int, len(gates))
	for index := range gates {
		gate := &gates[index]
		for _, out := range gate.Outputs {
			if _, exists := writers[out]; exists {
				return errs.Errorf(gate.At, "duplicate result \"%s\"", out)
			}
			writers[out] = index
		}
	}
	for index := range gates {
		gate := &gates[index]
		for _, input := range gate.Inputs {
			name, ok := operandName(input)
			if !ok {
				continue
			}
			if slices.Contains(gate.Outputs, name) {
				return errs.Errorf(gate.At, "gate reads its own output \"%s\"", name)
			}
			if src, exists := writers[name]; exists && src >= index {
				known := namesBefore(gates, index)
				return errs.Errorf(gate.At, "result \"%s\" is not defined yet; results are %s", name, known)
			}
		}
	}
	col := make([]uint32, len(gates))
	for index := range gates {
		gate := &gates[index]
		var depth uint32 = 1
		for _, input := range gate.Inputs {
			name, ok := operandName(input)
			if !ok {
				continue
			}
			if src, exists := writers[name]; exists {
				if col[src]+1 > depth {
					depth = col[src] + 1
				}
			}
		}
		if depth > maxDepth {
			return errs.New(gate.At, "logic depth past 64")
		}
		col[index] = depth
	}
	for index := range gates {
		gates[index].Column = col[index]
	}
	return nil
}

func namesBefore(gates []Gate, index int) string {
	var names []string
	for i := 0; i < index; i++ {
		names = append(names, gates[i].Outputs...)
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// Format renders net as canonical, human-readable .tgw source, preserving comments.
func Format(net *Netlist) string {
	var out []byte
	out = appendComments(out, net.Notes.Gtl.Leading)
	out = append(out, "@gtl"...)
	out = appendTrailing(out, net.Notes.Gtl.Trailing, net.Notes.Gtl.HasTrailing)
	out = append(out, '\n')
	if net.HasTitle {
		out = appendDirective(out, net.Notes.Title, "title", net.Title)
	}
	if net.HasFooter {
		out = appendDirective(out, net.Notes.Footer, "footer", net.Footer)
	}
	if len(net.Gates) > 0 {
		out = append(out, '\n')
	}
	for i := range net.Gates {
		gate := &net.Gates[i]
		out = appendComments(out, gate.Leading)
		out = append(out, gate.Kind.Name()...)
		for _, input := range gate.Inputs {
			out = append(out, ' ')
			out = appendOperand(out, input)
		}
		out = append(out, " ->"...)
		for _, output := range gate.Outputs {
			out = append(out, ' ')
			out = appendName(out, output)
		}
		out = appendTrailing(out, gate.Trailing, gate.HasTrailing)
		out = append(out, '\n')
	}
	out = appendComments(out, net.Notes.End)
	return string(out)
}

func appendDirective(out []byte, remark scan.Remark, key, value string) []byte {
	out = appendComments(out, remark.Leading)
	out = append(out, '@')
	out = append(out, key...)
	if value != "" {
		out = append(out, ' ')
		out = appendPhrase(out, value)
	}
	out = appendTrailing(out, remark.Trailing, remark.HasTrailing)
	return append(out, '\n')
}

func appendOperand(out []byte, op Operand) []byte {
	if op.IsConst {
		return svgw.AppendI64(out, op.Const)
	}
	return appendName(out, op.Name)
}

func appendName(out []byte, name string) []byte {
	if nameNeedsQuotes(name) {
		return appendQuoted(out, name)
	}
	return append(out, name...)
}

func nameNeedsQuotes(name string) bool {
	if name == "" {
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

func appendPhrase(out []byte, text string) []byte {
	if text == "" || strings.TrimSpace(text) != text {
		return appendQuoted(out, text)
	}
	for _, r := range text {
		if unicode.IsControl(r) {
			return appendQuoted(out, text)
		}
		switch r {
		case '#', '"', '\'', '\\':
			return appendQuoted(out, text)
		}
	}
	return append(out, text...)
}

func appendQuoted(out []byte, value string) []byte {
	const hexDigits = "0123456789abcdef"
	out = append(out, '"')
	for _, r := range value {
		switch r {
		case '"':
			out = append(out, `\"`...)
		case '\\':
			out = append(out, `\\`...)
		case '\n':
			out = append(out, `\n`...)
		case '\r':
			out = append(out, `\r`...)
		case '\t':
			out = append(out, `\t`...)
		default:
			if r >= 0 && r <= 0x1f {
				out = append(out, `\u00`...)
				out = append(out, hexDigits[(r>>4)&0xf], hexDigits[r&0xf])
			} else {
				out = utf8.AppendRune(out, r)
			}
		}
	}
	return append(out, '"')
}

func appendComments(out []byte, comments []string) []byte {
	for _, comment := range comments {
		out = append(out, '#')
		if comment != "" {
			out = append(out, ' ')
			out = append(out, comment...)
		}
		out = append(out, '\n')
	}
	return out
}

func appendTrailing(out []byte, trailing string, hasTrailing bool) []byte {
	if hasTrailing {
		out = append(out, " #"...)
		if trailing != "" {
			out = append(out, ' ')
			out = append(out, trailing...)
		}
	}
	return out
}
