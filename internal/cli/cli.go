// Package cli implements the tgw command-line interface, matching the Rust
// reference binary's flag parsing, file safety checks, and Unicode diagnostics.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/guide"
)

// HelpText is the exact usage text printed by --help and -h.
const HelpText = "The Great Wave \u2014 ASIC timing diagrams in a text language people and agents can both write, rendered as compact SVG.\n" +
	"\n" +
	"Usage: tgw [OPTIONS] [INPUT]\n" +
	"\n" +
	"Renders a .tgw diagram to SVG.\n" +
	"\n" +
	"Arguments:\n" +
	"  INPUT                Diagram to read (.tgw); omit or use - for stdin\n" +
	"\n" +
	"Options:\n" +
	"  -i, --input PATH     Input file (alternative to positional INPUT)\n" +
	"  -o, --output PATH    Write output to a file; omit or use - for stdout\n" +
	"      --convert        Reprint input as canonical .tgw text\n" +
	"  -t, --indent N       Indent SVG output by N spaces (default: compact)\n" +
	"  -h, --help           Show this help\n" +
	"  -v, --version        Show version\n" +
	"\n" +
	"Examples:\n" +
	"  tgw diagram.tgw -o diagram.svg\n" +
	"  tgw diagram.tgw --convert\n" +
	"  tgw < diagram.tgw > diagram.svg\n" +
	"\n" +
	"Language:\n" +
	"  One signal per line: name: wave => labels ; node=\n" +
	"  A # comment is kept. // is not a .tgw comment.\n" +
	"  Wave symbols: p n P N h l H L 0 1 x d u z = 2-9\n" +
	"  . repeats, | is a gap, and <...> is half a cycle.\n" +
	"  node=.a.b. names cycles with one letter. . skips a cycle.\n" +
	"  An uppercase letter is a node with no label. [setup] is one cycle with a word.\n" +
	"  @edge setup~>hold \"tSU\" draws an arrow between two nodes.\n" +
	"  A missing node or an unknown connector is an error.\n" +
	"  A file that starts with @wvf is a timing diagram.\n" +
	"  A file that starts with @asm is an ASM chart. Indent matters only there.\n" +
	"  0 continues down and 1 leaves to the right.\n" +
	"  A file that starts with @hls is a schedule. Time runs down, one band per cycle.\n" +
	"  !N keeps that unit busy for N cycles.\n" +
	"  A file that starts with @gtl is a gate netlist. Signals run left to right.\n" +
	"  not takes one input, mux takes a select and two data inputs, and the rest take two.\n" +
	"\n" +
	"Additional options:\n" +
	"      --check          Validate the full render and print a report instead of SVG\n" +
	"      --json           With --check, write the report or diagnostic as JSON to stdout\n" +
	"      --theme NAME     SVG palette: light (default) or dark\n" +
	"\n" +
	"Diagram examples (one input each):\n" + guide.Examples

// Runner provides the version string and diagram operations used by the CLI.
type Runner struct {
	Version      string
	RenderThemed func(src string, out *[]byte, indent uint8, theme *tgw.Scheme) error
	ToTGW        func(src string) (string, error)
	Check        func(src string) (tgw.Report, error)
}

type action uint8

const (
	actionRender action = iota
	actionConvert
	actionCheck
	actionHelp
	actionVersion
)

type options struct {
	input     string
	hasInput  bool
	output    string
	hasOutput bool
	indent    uint8
	theme     *tgw.Scheme
	json      bool
	action    action
}

// RunOS executes the CLI using process arguments and standard I/O, returning
// the process exit code (0 on success, 1 on error).
func RunOS(runner Runner) int {
	ignoreSIGPIPE()
	return Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, runner)
}

var errReported = errors.New("diagnostic written to stdout")

// Run executes the CLI with explicit arguments, streams, and callbacks,
// returning 0 on success or 1 on failure. Only --check --json reports source
// errors on stdout; other diagnostics go to stderr.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer, runner Runner) int {
	if err := run(args, stdin, stdout, runner); err != nil {
		if err != errReported {
			_, _ = fmt.Fprintf(stderr, "tgw: %s\n", err.Error())
		}
		return 1
	}
	return 0
}

func run(args []string, stdin io.Reader, stdout io.Writer, runner Runner) error {
	opts, err := parseOptions(args)
	if err != nil {
		return err
	}
	switch opts.action {
	case actionHelp:
		return writeStdout(stdout, []byte(HelpText))
	case actionVersion:
		version := runner.Version
		if version == "" {
			version = tgw.Version
		}
		return writeStdout(stdout, []byte(version+"\n"))
	}

	hasFileInput := opts.hasInput && opts.input != "-"
	hasFileOutput := opts.hasOutput && opts.output != "-"

	if opts.action == actionRender && hasFileInput && hasFileOutput {
		if sameFile(opts.input, opts.output) {
			return fmt.Errorf("%s: the output would overwrite the diagram", opts.output)
		}
	}

	label := "stdin"
	var raw []byte
	if hasFileInput {
		label = opts.input
		raw, err = os.ReadFile(opts.input)
		if err != nil {
			return fmt.Errorf("%s: %v", opts.input, unwrapPathErr(err))
		}
	} else {
		raw, err = io.ReadAll(stdin)
		if err != nil {
			return fmt.Errorf("stdin: %v", err)
		}
	}
	// Check locates invalid UTF-8 in the source; other modes keep the Rust stream error.
	if opts.action != actionCheck && !utf8.Valid(raw) {
		return fmt.Errorf("%s: stream did not contain valid UTF-8", label)
	}
	source := string(raw)

	var out []byte
	switch opts.action {
	case actionCheck:
		if runner.Check == nil {
			return errors.New("checker not configured")
		}
		var report tgw.Report
		report, err = runner.Check(source)
		if opts.json {
			if err == nil {
				return writeJSON(stdout, report)
			}
			failure := struct {
				Version int            `json:"version"`
				Error   tgw.Diagnostic `json:"error"`
			}{tgw.ReportVersion, tgw.Diagnose(source, err)}
			if err := writeJSON(stdout, failure); err != nil {
				return err
			}
			return errReported
		}
		if err == nil {
			out = fmt.Appendf(out, "%s: %g x %g, %d bytes\n", report.Kind, report.Width, report.Height, report.Bytes)
			for _, warning := range report.Warnings {
				out = fmt.Appendf(out, "warning: %s\n", warning)
			}
		}
	case actionConvert:
		if runner.ToTGW == nil {
			return errors.New("converter not configured")
		}
		var text string
		text, err = runner.ToTGW(source)
		out = []byte(text)
	case actionRender:
		if runner.RenderThemed == nil {
			return errors.New("renderer not configured")
		}
		err = runner.RenderThemed(source, &out, opts.indent, opts.theme)
	}
	if err != nil {
		if !hasFileInput {
			label = "<stdin>"
		}
		offset, msg := errorDetails(err)
		return errors.New(Diagnostic(label, source, offset, msg))
	}

	out = terminate(out)
	if hasFileOutput {
		if err := os.WriteFile(opts.output, out, 0o666); err != nil {
			return fmt.Errorf("%s: %v", opts.output, unwrapPathErr(err))
		}
		return nil
	}
	return writeStdout(stdout, out)
}

func parseOptions(args []string) (options, error) {
	cfg := options{action: actionRender}
	var check, hasIndent bool
	positionalOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !positionalOnly && arg == "--" {
			positionalOnly = true
			continue
		}
		if !positionalOnly && strings.HasPrefix(arg, "-") && arg != "-" {
			flag, inline, hasInline := strings.Cut(arg, "=")
			switch {
			case (flag == "-h" || flag == "--help") && !hasInline:
				cfg.action = actionHelp
				return cfg, nil
			case (flag == "-v" || flag == "--version") && !hasInline:
				cfg.action = actionVersion
				return cfg, nil
			case flag == "--convert" && !hasInline:
				cfg.action = actionConvert
			case flag == "--check" && !hasInline:
				check = true
			case flag == "--json" && !hasInline:
				cfg.json = true
			case flag == "-i" || flag == "--input" ||
				flag == "-o" || flag == "--output" ||
				flag == "-t" || flag == "--indent" || flag == "--theme":
				var value string
				if hasInline {
					value = inline
				} else {
					i++
					if i >= len(args) {
						return options{}, fmt.Errorf("%s needs a value", flag)
					}
					value = args[i]
				}
				if value == "" {
					return options{}, fmt.Errorf("%s needs a value", flag)
				}
				switch flag {
				case "-i", "--input":
					if cfg.hasInput {
						return options{}, errors.New("provide only one input file")
					}
					cfg.input = value
					cfg.hasInput = true
				case "-o", "--output":
					if cfg.hasOutput {
						return options{}, errors.New("provide only one output file")
					}
					cfg.output = value
					cfg.hasOutput = true
				case "-t", "--indent":
					v, ok := parseUint8(value)
					if !ok {
						return options{}, errors.New("--indent must be an integer from 0 to 255")
					}
					cfg.indent = v
					hasIndent = true
				case "--theme":
					switch value {
					case "light":
						cfg.theme = &tgw.Light
					case "dark":
						cfg.theme = &tgw.Dark
					default:
						return options{}, errors.New("--theme must be light or dark")
					}
				}
			default:
				return options{}, fmt.Errorf("unknown option %s; use --help for usage", arg)
			}
		} else {
			if cfg.hasInput {
				return options{}, errors.New("provide only one input file")
			}
			cfg.input = arg
			cfg.hasInput = true
		}
	}
	if check {
		if cfg.action == actionConvert || cfg.hasOutput || hasIndent {
			return options{}, errors.New("--check cannot be used with --convert, --output or --indent")
		}
		cfg.action = actionCheck
	} else if cfg.json {
		return options{}, errors.New("--json requires --check")
	}
	if cfg.theme != nil && cfg.action != actionRender {
		return options{}, errors.New("--theme requires SVG output")
	}
	return cfg, nil
}

// parseUint8 matches Rust's u8::from_str: optional leading '+' followed by one or
// more ASCII digits representing 0..=255.
func parseUint8(s string) (uint8, bool) {
	if s == "" {
		return 0, false
	}
	if s[0] == '+' {
		s = s[1:]
		if s == "" {
			return 0, false
		}
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseUint(s, 10, 8)
	if err != nil {
		return 0, false
	}
	return uint8(v), true
}

func terminate(output []byte) []byte {
	if len(output) == 0 || output[len(output)-1] != '\n' {
		return append(output, '\n')
	}
	return output
}

func writeJSON(w io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeStdout(w, append(data, '\n'))
}

func writeStdout(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			if isBrokenPipe(err) {
				return nil
			}
			return fmt.Errorf("stdout: %v", err)
		}
		if n == 0 {
			return fmt.Errorf("stdout: %v", io.ErrShortWrite)
		}
		data = data[n:]
	}
	return nil
}

func unwrapPathErr(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) && pe.Err != nil {
		return pe.Err
	}
	return err
}

func errorDetails(err error) (int, string) {
	var ee *errs.Error
	if errors.As(err, &ee) && ee != nil {
		return ee.Offset, ee.Message
	}
	return 0, err.Error()
}

// sameFile reports whether writing output would truncate input, including
// through path aliases, symlinks, hard links, or case differences on Windows.
func sameFile(input, output string) bool {
	if fiIn, errIn := os.Stat(input); errIn == nil {
		if fiOut, errOut := os.Stat(output); errOut == nil {
			if os.SameFile(fiIn, fiOut) {
				return true
			}
		}
	}
	resIn, okIn := resolvePath(input)
	resOut, okOut := resolvePath(output)
	if okIn && okOut {
		return pathsEqual(resIn, resOut)
	}
	return pathsEqual(input, output)
}

func resolvePath(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	// Resolve symlinks on the raw path before any lexical Clean/Abs so that
	// paths like "symlink/../file.tgw" follow OS symlink resolution first.
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		if abs, err := filepath.Abs(resolved); err == nil {
			return abs, true
		}
		return resolved, true
	}
	parent, base := splitRawParentBase(p)
	if base == "" || base == "." || base == ".." {
		return "", false
	}
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", false
	}
	absParent, err := filepath.Abs(resolvedParent)
	if err != nil {
		absParent = resolvedParent
	}
	return filepath.Join(absParent, base), true
}

// splitRawParentBase splits p into parent and final path element without
// lexically collapsing ".." segments across symlinks in parent.
func splitRawParentBase(p string) (parent, base string) {
	trimmed := p
	for len(trimmed) > 1 && os.IsPathSeparator(trimmed[len(trimmed)-1]) {
		trimmed = trimmed[:len(trimmed)-1]
	}
	idx := -1
	for i := len(trimmed) - 1; i >= 0; i-- {
		if os.IsPathSeparator(trimmed[i]) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ".", trimmed
	}
	base = trimmed[idx+1:]
	if idx == 0 {
		return trimmed[:1], base
	}
	parent = trimmed[:idx]
	// On Windows drive-root paths like "C:\foo", keep trailing separator on "C:\".
	if len(parent) == 2 && parent[1] == ':' {
		return trimmed[:idx+1], base
	}
	return parent, base
}

// Diagnostic formats a parse or render error with 1-based line and Unicode
// rune-column numbers and a bounded source excerpt pointing at offset.
func Diagnostic(label, source string, offset int, message string) string {
	offset = min(max(offset, 0), len(source))
	// Snap offsets inside a rune back to its start, but not an invalid UTF-8 byte.
	if offset < len(source) && !utf8.RuneStart(source[offset]) && utf8.ValidString(source) {
		for !utf8.RuneStart(source[offset]) {
			offset--
		}
	}
	line, column := errs.Position(source, offset)
	start := strings.LastIndexByte(source[:offset], '\n') + 1
	end := len(source)
	if idx := strings.IndexByte(source[offset:], '\n'); idx >= 0 {
		end = offset + idx
	}
	left := max(0, column-1-60)
	var snippet strings.Builder
	caret := 0
	if left != 0 {
		snippet.WriteRune('…')
		caret = 1
	}
	shown := caret
	lineSlice := source[start:end]
	trimmed := strings.TrimRight(lineSlice, "\r")
	runeIdx := 0
	taken := 0
	for _, c := range trimmed {
		if runeIdx >= left {
			if taken >= 160 {
				break
			}
			width := 1
			if c == '\t' {
				width = 4 - shown%4
				for k := 0; k < width; k++ {
					snippet.WriteByte(' ')
				}
			} else if unicode.IsControl(c) {
				snippet.WriteRune('\uFFFD')
			} else {
				snippet.WriteRune(c)
			}
			if runeIdx < column-1 {
				caret += width
			}
			shown += width
			taken++
		}
		runeIdx++
	}
	if utf8.RuneCountInString(lineSlice) > left+160 {
		snippet.WriteRune('…')
	}
	lineStr := strconv.Itoa(line)
	gutter := strings.Repeat(" ", len(lineStr))
	return fmt.Sprintf(
		"%s:%d:%d: %s\n %s | %s\n %s | %s^",
		label,
		line,
		column,
		message,
		lineStr,
		snippet.String(),
		gutter,
		strings.Repeat(" ", caret),
	)
}
