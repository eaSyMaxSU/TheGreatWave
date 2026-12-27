// Package asm parses, formats, lays out, and renders line-oriented ASM charts.
//
// A chart is a list of state boxes. Each box has Moore outputs and one exit:
// a link, or a decision whose 0 path continues down and whose 1 path leaves
// to the right. Indentation is significant only in ASM charts.
package asm

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
)

const (
	maxStates = 256
	maxDepth  = 32
	maxLines  = 32
)

// Chart is the parsed ASM chart model.
type Chart struct {
	HasTitle  bool
	Title     string
	HasFooter bool
	Footer    string
	Notes     Notes
	States    []State
}

// Notes preserves comments attached to chart directives and trailing lines.
type Notes struct {
	ASM    scan.Remark
	Title  scan.Remark
	Footer scan.Remark
	End    []string
}

// State is a single state block with its Moore outputs and exit.
type State struct {
	Name        string
	At          int
	Outputs     []Line
	Exit        Exit
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// Line is a Moore output line inside a state block.
type Line struct {
	Text        string
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// ExitKind identifies the exit of a state block.
type ExitKind uint8

const (
	ExitNone ExitKind = iota
	ExitLink
	ExitDecision
)

// Exit describes how control leaves a state block.
type Exit struct {
	Kind     ExitKind
	Link     Link
	Decision *Decision
}

// Link is a transition to a named target state.
type Link struct {
	Target      string
	At          int
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// Decision is a binary branch on a condition.
type Decision struct {
	Condition   string
	Leading     []string
	Trailing    string
	HasTrailing bool
	Zero        Branch
	One         Branch
}

// Branch is one arm (0 or 1) of a Decision, with an optional conditional output.
type Branch struct {
	HasCond     bool
	Cond        string
	Next        Next
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// NextKind identifies whether a branch terminates in a state link or nested decision.
type NextKind uint8

const (
	NextLink NextKind = iota
	NextDecision
)

// Next is the target of a Branch.
type Next struct {
	Kind     NextKind
	Link     Link
	Decision *Decision
}

func isASMDirective(line string) bool {
	rest, ok := strings.CutPrefix(line, "@asm")
	if !ok {
		return false
	}
	if len(rest) == 0 {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsSpace(r)
}

func shiftErrOffset(err *errs.Error, base int) *errs.Error {
	if err != nil && base != 0 {
		err.Offset += base
	}
	return err
}

func remarkFromLine(line scan.RawLine) scan.Remark {
	return scan.Remark{
		Leading:     line.Leading,
		Trailing:    line.Trailing,
		HasTrailing: line.HasTrailing,
	}
}

// Parse parses an ASM chart from source.
func Parse(source string) (*Chart, *errs.Error) {
	norm, base := scan.StripBOM(source)
	lines, err := scan.RawLines(norm)
	if err != nil {
		return nil, shiftErrOffset(err, base)
	}
	if len(lines) == 0 {
		return nil, errs.New(base, "@asm takes no arguments")
	}
	first := lines[0]
	if !isASMDirective(first.Text) || first.Indent != 0 {
		return nil, errs.New(base+first.At, "an ASM chart starts with @asm")
	}
	if first.Text != "@asm" {
		return nil, errs.New(base+first.At, "@asm takes no arguments")
	}
	chart := &Chart{
		Notes: Notes{
			ASM: remarkFromLine(first),
		},
	}
	index := 1
	for index < len(lines) {
		line := lines[index]
		if line.Text == "" {
			chart.Notes.End = line.Leading
			break
		}
		if line.Indent != 0 {
			return nil, errs.New(base+line.At, "a state name starts at the beginning of the line")
		}
		if directive, ok := strings.CutPrefix(line.Text, "@"); ok {
			key, value := splitDirective(directive)
			valueAt := line.At + len(line.Text) - len(value)
			switch key {
			case "asm":
				return nil, errs.New(base+line.At, "@asm is already started")
			case "title":
				if chart.HasTitle {
					return nil, errs.New(base+line.At, "duplicate @title")
				}
				if len(chart.States) > 0 {
					return nil, errs.New(base+line.At, "directives belong before the states")
				}
				if value != "" {
					txt, err := scan.Text(value, valueAt)
					if err != nil {
						return nil, shiftErrOffset(err, base)
					}
					chart.Title = txt
				}
				chart.HasTitle = true
				chart.Notes.Title = remarkFromLine(line)
			case "footer":
				if chart.HasFooter {
					return nil, errs.New(base+line.At, "duplicate @footer")
				}
				if len(chart.States) > 0 {
					return nil, errs.New(base+line.At, "directives belong before the states")
				}
				if value != "" {
					txt, err := scan.Text(value, valueAt)
					if err != nil {
						return nil, shiftErrOffset(err, base)
					}
					chart.Footer = txt
				}
				chart.HasFooter = true
				chart.Notes.Footer = remarkFromLine(line)
			case "end":
				return nil, errs.New(base+line.At, "@end is not used in an ASM chart")
			default:
				return nil, errs.Errorf(base+line.At, "unknown directive @%s", key)
			}
			index++
			continue
		}
		if !strings.HasSuffix(line.Text, ":") {
			return nil, errs.New(base+line.At, "expected a state name followed by ':'")
		}
		if len(chart.States) == maxStates {
			return nil, errs.New(base+line.At, "ASM chart exceeds 256 states")
		}
		name, err := parseStateName(line.Text, line.At)
		if err != nil {
			return nil, shiftErrOffset(err, base)
		}
		at := line.At
		leading := line.Leading
		trailing := line.Trailing
		hasTrailing := line.HasTrailing
		index++
		outputs, exit, err := parseBody(lines, &index, 0)
		if err != nil {
			return nil, shiftErrOffset(err, base)
		}
		count := visualLines(name)
		for _, out := range outputs {
			count += visualLines(out.Text)
		}
		if count > maxLines {
			return nil, errs.New(base+at, "state box exceeds 32 lines")
		}
		chart.States = append(chart.States, State{
			Name:        name,
			At:          at,
			Outputs:     outputs,
			Exit:        exit,
			Leading:     leading,
			Trailing:    trailing,
			HasTrailing: hasTrailing,
		})
	}
	if err := resolveLinks(chart); err != nil {
		return nil, shiftErrOffset(err, base)
	}
	return chart, nil
}

func splitDirective(directive string) (key, value string) {
	idx := strings.IndexFunc(directive, unicode.IsSpace)
	if idx < 0 {
		return directive, ""
	}
	return directive[:idx], strings.TrimSpace(directive[idx:])
}

func parseBody(lines []scan.RawLine, index *int, parent int) ([]Line, Exit, *errs.Error) {
	var outputs []Line
	exit := Exit{Kind: ExitNone}
	for *index < len(lines) {
		line := lines[*index]
		if line.Text == "" || line.Indent <= parent {
			break
		}
		if strings.HasPrefix(line.Text, "@") {
			return nil, Exit{}, errs.New(line.At, "directives belong before the states")
		}
		if startsDecision(line.Text) {
			if exit.Kind != ExitNone {
				return nil, Exit{}, errs.New(line.At, "a state has one exit")
			}
			dec, err := parseDecision(lines, index, 1)
			if err != nil {
				return nil, Exit{}, err
			}
			exit = Exit{Kind: ExitDecision, Decision: dec}
			continue
		}
		if startsLink(line.Text) {
			if exit.Kind != ExitNone {
				return nil, Exit{}, errs.New(line.At, "a state has one exit")
			}
			link, err := parseUnconditional(line)
			if err != nil {
				return nil, Exit{}, err
			}
			indent := line.Indent
			*index++
			if *index < len(lines) && lines[*index].Text != "" && lines[*index].Indent > indent {
				return nil, Exit{}, errs.New(lines[*index].At, "a state link cannot contain nested lines")
			}
			exit = Exit{Kind: ExitLink, Link: link}
			continue
		}
		if exit.Kind != ExitNone {
			return nil, Exit{}, errs.New(line.At, "Moore outputs come before the exit")
		}
		body := line.Text
		if line.Text[0] == '\'' || line.Text[0] == '"' {
			txt, err := scan.Text(line.Text, line.At)
			if err != nil {
				return nil, Exit{}, err
			}
			body = txt
		}
		outputs = append(outputs, Line{
			Text:        body,
			Leading:     line.Leading,
			Trailing:    line.Trailing,
			HasTrailing: line.HasTrailing,
		})
		*index++
	}
	return outputs, exit, nil
}

func parseDecision(lines []scan.RawLine, index *int, depth uint32) (*Decision, *errs.Error) {
	if depth > maxDepth {
		at := 0
		if *index < len(lines) {
			at = lines[*index].At
		}
		return nil, errs.New(at, "decision nesting exceeds 32 levels")
	}
	line := lines[*index]
	condition, err := decisionCondition(line.Text, line.At)
	if err != nil {
		return nil, err
	}
	headerIndent := line.Indent
	at := line.At
	leading := line.Leading
	trailing := line.Trailing
	hasTrailing := line.HasTrailing
	*index++
	if *index >= len(lines) || lines[*index].Text == "" || lines[*index].Indent <= headerIndent {
		return nil, missingExits(at)
	}
	exitIndent := lines[*index].Indent
	zero, one, err := parseExits(lines, index, at, exitIndent, exitIndent, true, depth)
	if err != nil {
		return nil, err
	}
	return &Decision{
		Condition:   condition,
		Leading:     leading,
		Trailing:    trailing,
		HasTrailing: hasTrailing,
		Zero:        zero,
		One:         one,
	}, nil
}

func parseNestedExits(
	lines []scan.RawLine,
	index *int,
	headerIndent int,
	headerAt int,
	condition string,
	depth uint32,
) (*Decision, *errs.Error) {
	if depth > maxDepth {
		return nil, errs.New(headerAt, "decision nesting exceeds 32 levels")
	}
	exitIndent := lines[*index].Indent
	zero, one, err := parseExits(lines, index, headerAt, exitIndent, headerIndent, false, depth)
	if err != nil {
		return nil, err
	}
	return &Decision{
		Condition: condition,
		Zero:      zero,
		One:       one,
	}, nil
}

func missingExits(at int) *errs.Error {
	return errs.New(at, "decision needs exits 0 and 1").With("asm.missing_exits", "Indent one 0 branch and one 1 branch under the decision.")
}

func parseExits(
	lines []scan.RawLine,
	index *int,
	headerAt int,
	exitIndent int,
	boundIndent int,
	inclusive bool,
	depth uint32,
) (Branch, Branch, *errs.Error) {
	var zero, one Branch
	var hasZero, hasOne bool
	var count uint8
	for *index < len(lines) && lines[*index].Text != "" {
		ind := lines[*index].Indent
		if inclusive {
			if ind < boundIndent {
				break
			}
		} else {
			if ind <= boundIndent {
				break
			}
		}
		if ind != exitIndent {
			return Branch{}, Branch{}, errs.New(lines[*index].At, "decision exits must share an indent")
		}
		if count == 2 {
			return Branch{}, Branch{}, errs.New(lines[*index].At, "decision has an extra exit")
		}
		digit, branch, err := parseBranch(lines, index, depth)
		if err != nil {
			return Branch{}, Branch{}, err
		}
		if digit == '0' {
			if hasZero {
				return Branch{}, Branch{}, missingExits(headerAt)
			}
			zero = branch
			hasZero = true
		} else {
			if hasOne {
				return Branch{}, Branch{}, missingExits(headerAt)
			}
			one = branch
			hasOne = true
		}
		count++
	}
	if !hasZero || !hasOne {
		return Branch{}, Branch{}, missingExits(headerAt)
	}
	return zero, one, nil
}

func parseBranch(lines []scan.RawLine, index *int, depth uint32) (byte, Branch, *errs.Error) {
	line := lines[*index]
	digit, hasCond, cond, kind, value, err := splitExit(line.Text, line.At)
	if err != nil {
		return 0, Branch{}, err
	}
	leading := line.Leading
	trailing := line.Trailing
	hasTrailing := line.HasTrailing
	at := line.At
	lineIndent := line.Indent
	*index++
	var next Next
	switch kind {
	case exitKindTarget:
		if *index < len(lines) && lines[*index].Text != "" && lines[*index].Indent > lineIndent {
			return 0, Branch{}, errs.New(lines[*index].At, "a state link cannot contain nested lines")
		}
		next = Next{
			Kind: NextLink,
			Link: Link{
				Target: value,
				At:     at,
			},
		}
	case exitKindNested:
		if depth+1 > maxDepth {
			return 0, Branch{}, errs.New(at, "decision nesting exceeds 32 levels")
		}
		if *index >= len(lines) || lines[*index].Text == "" || lines[*index].Indent <= lineIndent {
			return 0, Branch{}, missingExits(at)
		}
		dec, err := parseNestedExits(lines, index, lineIndent, at, value, depth+1)
		if err != nil {
			return 0, Branch{}, err
		}
		next = Next{
			Kind:     NextDecision,
			Decision: dec,
		}
	}
	return digit, Branch{
		HasCond:     hasCond,
		Cond:        cond,
		Next:        next,
		Leading:     leading,
		Trailing:    trailing,
		HasTrailing: hasTrailing,
	}, nil
}

type exitKind uint8

const (
	exitKindTarget exitKind = iota
	exitKindNested
)

func splitExit(txt string, at int) (digit byte, hasCond bool, cond string, kind exitKind, val string, err *errs.Error) {
	if len(txt) > 0 {
		digit = txt[0]
	}
	if digit != '0' && digit != '1' {
		return 0, false, "", 0, "", errs.New(at, "decision exits start with 0 or 1")
	}
	rest := txt[1:]
	if len(rest) == 0 {
		return 0, false, "", 0, "", errs.New(at, "put a space after the exit digit")
	}
	firstRune, _ := utf8.DecodeRuneInString(rest)
	if !unicode.IsSpace(firstRune) {
		return 0, false, "", 0, "", errs.New(at, "put a space after the exit digit")
	}
	rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
	if rest == "" {
		return 0, false, "", 0, "", errs.New(at, "decision exit needs a state or a nested ?")
	}
	if rest[0] == '(' {
		inner, consumed, err := takeParen(rest, at+(len(txt)-len(rest)))
		if err != nil {
			return 0, false, "", 0, "", err
		}
		after := strings.TrimLeftFunc(rest[consumed:], unicode.IsSpace)
		if after == "" {
			return 0, false, "", 0, "", errs.New(at, "decision exit needs a state or a nested ?")
		}
		hasCond = true
		cond = inner
		rest = after
	}
	if condRest, ok := strings.CutPrefix(rest, "?"); ok {
		condText := strings.TrimSpace(condRest)
		if condText == "" {
			return 0, false, "", 0, "", errs.New(at, "decision needs a condition")
		}
		if condText[0] == '\'' || condText[0] == '"' {
			parsed, err := textOne(condText, at)
			if err != nil {
				return 0, false, "", 0, "", err
			}
			condText = parsed
		}
		return digit, hasCond, cond, exitKindNested, condText, nil
	}
	target, rem, err := oneName(rest, at)
	if err != nil {
		return 0, false, "", 0, "", err
	}
	if strings.TrimSpace(rem) != "" {
		return 0, false, "", 0, "", errs.New(at, "unexpected text after the state name")
	}
	return digit, hasCond, cond, exitKindTarget, target, nil
}

func parseUnconditional(line scan.RawLine) (Link, *errs.Error) {
	rest := strings.TrimSpace(line.Text[1:])
	if rest == "" {
		return Link{}, errs.New(line.At, "a link needs a state name")
	}
	target, rem, err := oneName(rest, line.At)
	if err != nil {
		return Link{}, err
	}
	if strings.TrimSpace(rem) != "" {
		return Link{}, errs.New(line.At, "unexpected text after the state name")
	}
	return Link{
		Target:      target,
		At:          line.At,
		Leading:     line.Leading,
		Trailing:    line.Trailing,
		HasTrailing: line.HasTrailing,
	}, nil
}

func startsDecision(txt string) bool {
	return txt == "?" || strings.HasPrefix(txt, "? ") || strings.HasPrefix(txt, "?\t")
}

func startsLink(txt string) bool {
	rest, ok := strings.CutPrefix(txt, ">")
	if !ok {
		return false
	}
	return rest == "" || (rest[0] != '=' && rest[0] != '-')
}

func decisionCondition(txt string, at int) (string, *errs.Error) {
	rest := strings.TrimSpace(txt[1:])
	if rest == "" {
		return "", errs.New(at, "decision needs a condition")
	}
	if rest[0] == '\'' || rest[0] == '"' {
		return textOne(rest, at)
	}
	return rest, nil
}

func parseStateName(line string, at int) (string, *errs.Error) {
	body := strings.TrimSpace(line[:len(line)-1])
	if body == "" {
		return "", errs.New(at, "state needs a name")
	}
	if body[0] == '\'' || body[0] == '"' {
		name, err := textOne(body, at)
		if err != nil {
			return "", err
		}
		if name == "" {
			return "", errs.New(at, "state needs a name")
		}
		return name, nil
	}
	if strings.ContainsFunc(body, unicode.IsSpace) {
		return "", errs.New(at, "a state name with spaces must be quoted")
	}
	if strings.ContainsRune(body, ':') {
		return "", errs.New(at, "a state name containing ':' must be quoted")
	}
	return body, nil
}

func oneName(s string, at int) (string, string, *errs.Error) {
	s = strings.TrimLeftFunc(s, unicode.IsSpace)
	if len(s) > 0 && (s[0] == '\'' || s[0] == '"') {
		parts, err := scan.Tokens(s, at)
		if err != nil {
			return "", "", err
		}
		if len(parts) != 1 {
			return "", "", errs.New(at, "expected one state name")
		}
		name := parts[0].Text
		if name == "" {
			return "", "", errs.New(at, "state needs a name")
		}
		return name, "", nil
	}
	end := strings.IndexFunc(s, unicode.IsSpace)
	if end < 0 {
		end = len(s)
	}
	if end == 0 {
		return "", "", errs.New(at, "decision exit needs a state or a nested ?")
	}
	return s[:end], s[end:], nil
}

func textOne(s string, at int) (string, *errs.Error) {
	parts, err := scan.Tokens(s, at)
	if err != nil {
		return "", err
	}
	if len(parts) != 1 {
		return "", errs.New(at, "expected one quoted string")
	}
	return parts[0].Text, nil
}

func takeParen(s string, at int) (string, int, *errs.Error) {
	i := 1
	depth := 1
	var quote rune
	escaped := false
	for i < len(s) {
		c, n := utf8.DecodeRuneInString(s[i:])
		if escaped {
			escaped = false
			i += n
			continue
		}
		if quote != 0 {
			if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			i += n
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			i += n
			if depth == 0 {
				inside := strings.TrimSpace(s[1 : i-1])
				if len(inside) > 0 && (inside[0] == '\'' || inside[0] == '"') {
					txt, err := textOne(inside, at+1)
					if err != nil {
						return "", 0, err
					}
					return txt, i, nil
				}
				return inside, i, nil
			}
			continue
		}
		i += n
	}
	return "", 0, errs.New(at, "unclosed conditional output")
}

func visualLines(s string) int {
	return max(strings.Count(s, "\n")+1, 1)
}

func resolveLinks(chart *Chart) *errs.Error {
	names := make(map[string]int, len(chart.States))
	for index, state := range chart.States {
		if _, exists := names[state.Name]; exists {
			return errs.Errorf(state.At, "duplicate state %s", quotePlain(state.Name))
		}
		names[state.Name] = index
	}
	for _, state := range chart.States {
		if err := checkExit(state.Exit, names, chart); err != nil {
			return err
		}
	}
	return nil
}

func checkExit(exit Exit, names map[string]int, chart *Chart) *errs.Error {
	switch exit.Kind {
	case ExitNone:
		return nil
	case ExitLink:
		return checkLink(exit.Link, names, chart)
	case ExitDecision:
		if err := checkBranch(exit.Decision.Zero, names, chart); err != nil {
			return err
		}
		return checkBranch(exit.Decision.One, names, chart)
	}
	return nil
}

func checkBranch(branch Branch, names map[string]int, chart *Chart) *errs.Error {
	switch branch.Next.Kind {
	case NextLink:
		return checkLink(branch.Next.Link, names, chart)
	case NextDecision:
		if err := checkBranch(branch.Next.Decision.Zero, names, chart); err != nil {
			return err
		}
		return checkBranch(branch.Next.Decision.One, names, chart)
	}
	return nil
}

func checkLink(link Link, names map[string]int, chart *Chart) *errs.Error {
	if _, ok := names[link.Target]; ok {
		return nil
	}
	var known string
	if len(chart.States) == 0 {
		known = "there are no states"
	} else {
		list := make([]string, len(chart.States))
		for i, state := range chart.States {
			list[i] = state.Name
		}
		known = "states are " + strings.Join(list, ", ")
	}
	return errs.Errorf(link.At, "unknown state %s; %s", quotePlain(link.Target), known).With("asm.unknown_state", "Use an existing state or declare the target at column 1 followed by a colon.")
}

func quotePlain(name string) string {
	return `"` + name + `"`
}

// Format returns the canonical .tgw representation of chart, preserving comments.
func Format(chart *Chart) string {
	if chart == nil {
		return ""
	}
	var out strings.Builder
	est := 32 + len(chart.Title) + len(chart.Footer) + len(chart.States)*64
	out.Grow(est)
	writeComments(&out, 0, chart.Notes.ASM.Leading)
	out.WriteString("@asm")
	writeTrailing(&out, chart.Notes.ASM.HasTrailing, chart.Notes.ASM.Trailing)
	out.WriteByte('\n')
	if chart.HasTitle {
		writeDirective(&out, chart.Notes.Title, "title", chart.Title)
	}
	if chart.HasFooter {
		writeDirective(&out, chart.Notes.Footer, "footer", chart.Footer)
	}
	if len(chart.States) > 0 {
		out.WriteByte('\n')
	}
	for index, state := range chart.States {
		if index > 0 {
			out.WriteByte('\n')
		}
		writeComments(&out, 0, state.Leading)
		writeName(&out, state.Name)
		out.WriteByte(':')
		writeTrailing(&out, state.HasTrailing, state.Trailing)
		out.WriteByte('\n')
		for _, output := range state.Outputs {
			writeComments(&out, 1, output.Leading)
			writeIndent(&out, 1)
			writeOutput(&out, output.Text)
			writeTrailing(&out, output.HasTrailing, output.Trailing)
			out.WriteByte('\n')
		}
		switch state.Exit.Kind {
		case ExitNone:
		case ExitLink:
			writeLinkLine(&out, 1, state.Exit.Link)
		case ExitDecision:
			writeDecision(&out, 1, state.Exit.Decision)
		}
	}
	writeComments(&out, 0, chart.Notes.End)
	return out.String()
}

func writeDirective(out *strings.Builder, remark scan.Remark, key, value string) {
	writeComments(out, 0, remark.Leading)
	out.WriteByte('@')
	out.WriteString(key)
	if value != "" {
		out.WriteByte(' ')
		writePhrase(out, value)
	}
	writeTrailing(out, remark.HasTrailing, remark.Trailing)
	out.WriteByte('\n')
}

func writeDecision(out *strings.Builder, depth int, decision *Decision) {
	writeComments(out, depth, decision.Leading)
	writeIndent(out, depth)
	out.WriteString("? ")
	writePhrase(out, decision.Condition)
	writeTrailing(out, decision.HasTrailing, decision.Trailing)
	out.WriteByte('\n')
	writeBranch(out, depth+1, '0', decision.Zero)
	writeBranch(out, depth+1, '1', decision.One)
}

func writeBranch(out *strings.Builder, depth int, digit byte, branch Branch) {
	writeComments(out, depth, branch.Leading)
	writeIndent(out, depth)
	out.WriteByte(digit)
	if branch.HasCond {
		out.WriteByte(' ')
		writeParen(out, branch.Cond)
	}
	switch branch.Next.Kind {
	case NextLink:
		out.WriteByte(' ')
		writeName(out, branch.Next.Link.Target)
		writeTrailing(out, branch.HasTrailing, branch.Trailing)
		out.WriteByte('\n')
	case NextDecision:
		out.WriteString(" ? ")
		writePhrase(out, branch.Next.Decision.Condition)
		writeTrailing(out, branch.HasTrailing, branch.Trailing)
		out.WriteByte('\n')
		writeBranch(out, depth+1, '0', branch.Next.Decision.Zero)
		writeBranch(out, depth+1, '1', branch.Next.Decision.One)
	}
}

func writeLinkLine(out *strings.Builder, depth int, link Link) {
	writeComments(out, depth, link.Leading)
	writeIndent(out, depth)
	out.WriteString("> ")
	writeName(out, link.Target)
	writeTrailing(out, link.HasTrailing, link.Trailing)
	out.WriteByte('\n')
}

func writeOutput(out *strings.Builder, txt string) {
	if outputNeedsQuotes(txt) {
		writeQuoted(out, txt)
	} else {
		out.WriteString(txt)
	}
}

func outputNeedsQuotes(txt string) bool {
	if txt == "" || strings.TrimSpace(txt) != txt {
		return true
	}
	switch txt[0] {
	case '?', '>', '@', '#', '"', '\'':
		return true
	}
	for _, c := range txt {
		if unicode.IsControl(c) || c == '#' || c == '"' || c == '\'' || c == '\\' {
			return true
		}
	}
	return false
}

func writePhrase(out *strings.Builder, txt string) {
	if phraseNeedsQuotes(txt) {
		writeQuoted(out, txt)
	} else {
		out.WriteString(txt)
	}
}

func phraseNeedsQuotes(txt string) bool {
	if txt == "" || strings.TrimSpace(txt) != txt {
		return true
	}
	for _, c := range txt {
		if unicode.IsControl(c) || c == '#' || c == '"' || c == '\'' || c == '\\' {
			return true
		}
	}
	return false
}

func writeName(out *strings.Builder, name string) {
	if nameNeedsQuotes(name) {
		writeQuoted(out, name)
	} else {
		out.WriteString(name)
	}
}

func nameNeedsQuotes(name string) bool {
	if name == "" {
		return true
	}
	for _, c := range name {
		if unicode.IsSpace(c) || unicode.IsControl(c) {
			return true
		}
		switch c {
		case '#', '"', '\'', '\\', ':', '@', '?', '>', '(', ')':
			return true
		}
	}
	return false
}

func writeParen(out *strings.Builder, txt string) {
	out.WriteByte('(')
	if txt == "" || strings.TrimSpace(txt) != txt || strings.ContainsAny(txt, "()#\"'") {
		writeQuoted(out, txt)
	} else {
		out.WriteString(txt)
	}
	out.WriteByte(')')
}

func writeQuoted(out *strings.Builder, value string) {
	const hexDigits = "0123456789abcdef"
	out.WriteByte('"')
	for _, c := range value {
		switch c {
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
			if c >= 0 && c <= 0x1f {
				out.WriteString(`\u00`)
				out.WriteByte(hexDigits[(c>>4)&0xf])
				out.WriteByte(hexDigits[c&0xf])
			} else {
				out.WriteRune(c)
			}
		}
	}
	out.WriteByte('"')
}

func writeComments(out *strings.Builder, depth int, comments []string) {
	for _, comment := range comments {
		writeIndent(out, depth)
		out.WriteByte('#')
		if comment != "" {
			out.WriteByte(' ')
			out.WriteString(comment)
		}
		out.WriteByte('\n')
	}
}

func writeTrailing(out *strings.Builder, hasTrailing bool, trailing string) {
	if hasTrailing {
		out.WriteString(" #")
		if trailing != "" {
			out.WriteByte(' ')
			out.WriteString(trailing)
		}
	}
}

func writeIndent(out *strings.Builder, depth int) {
	for i := 0; i < depth; i++ {
		out.WriteString("  ")
	}
}
