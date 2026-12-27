package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/guide"
)

func findRefBin() string {
	if env := os.Getenv("TGW_RUST_REF"); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env
		}
	}
	exe := "tgw"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cand := filepath.Join("..", "..", "target", "release", exe)
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return ""
}

func mockRunner() Runner {
	return Runner{
		Version: "0.3.0",
		RenderThemed: func(src string, out *[]byte, indent uint8, theme *tgw.Scheme) error {
			*out = []byte("<svg indent=\"" + strconv.Itoa(int(indent)) + "\">" + src + "</svg>")
			return nil
		},
		ToTGW: func(src string) (string, error) {
			return "canonical:" + src, nil
		},
	}
}

func runRefBin(t *testing.T, stdin []byte, args ...string) (stdout, stderr string, exitCode int, ok bool) {
	t.Helper()
	refBinPath := findRefBin()
	if refBinPath == "" {
		return "", "", 0, false
	}
	cmd := exec.Command(refBinPath, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("exec ref bin: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), code, true
}

func TestPositionalInputOutputAndConversion(t *testing.T) {
	parsed, err := parseOptions([]string{"diagram.tgw", "--convert", "-o", "out.tgw"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !parsed.hasInput || parsed.input != "diagram.tgw" {
		t.Fatalf("input = (%v, %q)", parsed.hasInput, parsed.input)
	}
	if !parsed.hasOutput || parsed.output != "out.tgw" {
		t.Fatalf("output = (%v, %q)", parsed.hasOutput, parsed.output)
	}
	if parsed.action != actionConvert {
		t.Fatalf("action = %v", parsed.action)
	}

	parsed, err = parseOptions([]string{"--", "-named.tgw"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !parsed.hasInput || parsed.input != "-named.tgw" {
		t.Fatalf("input = (%v, %q)", parsed.hasInput, parsed.input)
	}

	parsed, err = parseOptions([]string{"--input=-", "--output=-", "--indent=2"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if parsed.input != "-" || parsed.output != "-" || parsed.indent != 2 {
		t.Fatalf("parsed = %+v", parsed)
	}

	parsed, err = parseOptions([]string{"-t", "+255", "-i", "in.tgw"})
	if err != nil || parsed.indent != 255 || parsed.input != "in.tgw" {
		t.Fatalf("parsed = %+v, err = %v", parsed, err)
	}

	// Interspersed flags and positional argument.
	parsed, err = parseOptions([]string{"-t0", "a.tgw"})
	if err == nil {
		t.Fatalf("expected -t0 to fail as unknown option, got %+v", parsed)
	}
	parsed, err = parseOptions([]string{"-t", "4", "a.tgw", "-o", "b.svg"})
	if err != nil || parsed.indent != 4 || parsed.input != "a.tgw" || parsed.output != "b.svg" {
		t.Fatalf("parsed = %+v, err = %v", parsed, err)
	}
}

func TestMalformedOptionsFailWithoutSilentlyIgnoringPaths(t *testing.T) {
	cases := [][]string{
		{"a", "b"},
		{"a", "-i", "b"},
		{"-o", "a", "-o", "b"},
		{"--input"},
		{"-i"},
		{"-o"},
		{"-t"},
		{"--input="},
		{"--output="},
		{"--indent="},
		{"--indent", "-1"},
		{"--indent=256"},
		{"--indent=+"},
		{"--indent=++2"},
		{"--indent=1_0"},
		{"--unknown"},
		{"--convert=yes"},
		{"--help=1"},
		{"--version=1"},
		{"-V"},
		{"--watch"},
		{"--view"},
		{"-w"},
		{"--", "a", "-o", "b"},
	}
	for _, args := range cases {
		if _, err := parseOptions(args); err == nil {
			t.Fatalf("expected error for args %v", args)
		}
		var outBuf, errBuf bytes.Buffer
		code := Run(args, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
		if code != 1 {
			t.Fatalf("args %v: code=%d, want 1", args, code)
		}
		if refOut, refErr, refCode, ok := runRefBin(t, nil, args...); ok {
			if refCode != code || refOut != outBuf.String() || refErr != errBuf.String() {
				t.Fatalf("args %v mismatch with ref bin:\n go:  code=%d out=%q err=%q\n ref: code=%d out=%q err=%q",
					args, code, outBuf.String(), errBuf.String(), refCode, refOut, refErr)
			}
		}
	}
}

func TestCheckAndThemeOptionErrors(t *testing.T) {
	output := filepath.Join(t.TempDir(), "out.svg")
	runner := mockRunner()
	runner.Check = tgw.Check
	for _, args := range [][]string{
		{"--json"}, {"--json", "--convert"}, {"--check=true"}, {"--check", "--json=1"},
		{"--check", "--convert"}, {"--convert", "--check"},
		{"--check", "--json", "-o", output}, {"--output=" + output, "--check"},
		{"--check", "-t", "0"}, {"--indent=2", "--check"},
		{"--theme=light", "--check"}, {"--check", "--theme", "dark"},
		{"--convert", "--theme=dark"}, {"--theme"}, {"--theme="}, {"--theme", "auto"},
	} {
		var out, stderr bytes.Buffer
		code := Run(args, strings.NewReader("clk: p"), &out, &stderr, runner)
		if code != 1 || out.Len() != 0 || !strings.HasPrefix(stderr.String(), "tgw: ") {
			t.Fatalf("args %v: code=%d out=%q err=%q", args, code, out.String(), stderr.String())
		}
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("--check must not create %q: %v", output, err)
	}
}

func TestCheckTextIncludesWarnings(t *testing.T) {
	runner := Runner{Check: func(src string) (tgw.Report, error) {
		return tgw.Report{Kind: "wvf", Width: 125.5, Height: 80, Bytes: 900, Warnings: []string{"first", "second"}}, nil
	}}
	var out, stderr bytes.Buffer
	code := Run([]string{"--check", "-"}, strings.NewReader("clk: p"), &out, &stderr, runner)
	if code != 0 || stderr.Len() != 0 || out.String() != "wvf: 125.5 x 80, 900 bytes\nwarning: first\nwarning: second\n" {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), stderr.String())
	}
}

func TestHelpAndVersionMatchReference(t *testing.T) {
	for _, flag := range []string{
		"--input",
		"--output",
		"--convert",
		"--indent",
		"--check",
		"--json",
		"--theme",
		"--help",
		"--version",
	} {
		if !strings.Contains(HelpText, flag) {
			t.Fatalf("HelpText missing %s", flag)
		}
	}
	if strings.Contains(HelpText, "--watch") || strings.Contains(HelpText, "--view") {
		t.Fatalf("HelpText contains unsupported flag")
	}
	parsed, err := parseOptions([]string{"--help", "--unknown"})
	if err != nil || parsed.action != actionHelp {
		t.Fatalf("--help short-circuit failed: %+v, %v", parsed, err)
	}
	for _, needle := range []string{
		"people and agents",
		"name: wave => labels ; node=",
		"p n P N h l H L 0 1 x d u z = 2-9",
		"[setup]",
		`@edge setup~>hold "tSU"`,
		"A # comment",
		guide.Examples,
	} {
		if !strings.Contains(HelpText, needle) {
			t.Fatalf("HelpText missing %q", needle)
		}
	}

	for _, args := range [][]string{{"--help"}, {"-h"}, {"--version"}, {"-v"}, {"--help", "--unknown"}, {"-v", "--unknown"}} {
		var outBuf, errBuf bytes.Buffer
		code := Run(args, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("args %v: code=%d err=%q", args, code, errBuf.String())
		}
		if refOut, refErr, refCode, ok := runRefBin(t, nil, args...); ok {
			matches := outBuf.String() == refOut
			if args[0] == "--help" || args[0] == "-h" {
				matches = outBuf.String() == HelpText && strings.HasPrefix(HelpText, refOut)
			}
			if refCode != code || !matches || refErr != errBuf.String() {
				t.Fatalf("args %v mismatch with ref bin:\n go:  %q\n ref: %q", args, outBuf.String(), refOut)
			}
		}
	}
}

func TestRenderRefusesToOverwriteDiagramAndAllowsInPlaceConvert(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "a.tgw")
	original := "clk: p\n"
	if err := os.WriteFile(input, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	alias := filepath.Join(dir, ".", "a.tgw")
	if !sameFile(input, alias) {
		t.Fatalf("expected sameFile(%q, %q) to be true", input, alias)
	}
	if sameFile(input, filepath.Join(dir, "a.svg")) {
		t.Fatalf("expected sameFile for a.svg to be false")
	}

	hard := filepath.Join(dir, "hard.tgw")
	if err := os.Link(input, hard); err != nil {
		t.Fatalf("hard link: %v", err)
	}
	if !sameFile(input, hard) {
		t.Fatalf("expected sameFile for hard link %q", hard)
	}

	if runtime.GOOS == "windows" {
		upper := filepath.Join(dir, "A.TGW")
		if !sameFile(input, upper) {
			t.Fatalf("expected sameFile for Windows case alias %q", upper)
		}
		nonExistentIn := filepath.Join(dir, "missing.tgw")
		nonExistentOut := filepath.Join(dir, "MISSING.TGW")
		if !sameFile(nonExistentIn, nonExistentOut) {
			t.Fatalf("expected sameFile for non-existent Windows case alias")
		}
		// Unicode BMP case matching (ä == Ä), while Kelvin (U+212A) != k and
		// long s (U+017F) != s, matching Win32 CompareStringOrdinal.
		if !sameFile(filepath.Join(dir, "missing_ä.tgw"), filepath.Join(dir, "missing_Ä.tgw")) {
			t.Fatalf("expected sameFile for Windows BMP Unicode case alias")
		}
		if sameFile(filepath.Join(dir, "missing_k.tgw"), filepath.Join(dir, "missing_\u212A.tgw")) {
			t.Fatalf("expected Kelvin sign not to match ASCII k under Windows ordinal compare")
		}
		if sameFile(filepath.Join(dir, "missing_s.tgw"), filepath.Join(dir, "missing_\u017F.tgw")) {
			t.Fatalf("expected long-s not to match ASCII s under Windows ordinal compare")
		}
	}

	// Symlink check (Windows may disallow unprivileged symlinks; skip only that subcheck if EPERM).
	link := filepath.Join(dir, "link.tgw")
	if err := os.Symlink(input, link); err == nil {
		if !sameFile(link, input) {
			t.Fatalf("expected sameFile for symlink %q -> %q", link, input)
		}
		var outBuf, errBuf bytes.Buffer
		code := Run([]string{link, "-o", input}, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
		if code != 1 || !strings.Contains(errBuf.String(), "the output would overwrite the diagram") {
			t.Fatalf("symlink overwrite check failed: code=%d err=%q", code, errBuf.String())
		}
	}

	// Ensure rendering over hard link or alias fails BEFORE truncating input and matches ref bin.
	for _, outPath := range []string{alias, hard} {
		var outBuf, errBuf bytes.Buffer
		code := Run([]string{input, "-o", outPath}, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
		if code != 1 {
			t.Fatalf("expected exit 1 for %s, got %d", outPath, code)
		}
		if !strings.Contains(errBuf.String(), "the output would overwrite the diagram") {
			t.Fatalf("unexpected stderr for %s: %q", outPath, errBuf.String())
		}
		if refOut, refErr, refCode, ok := runRefBin(t, nil, input, "-o", outPath); ok {
			if refCode != code || refOut != outBuf.String() || refErr != errBuf.String() {
				t.Fatalf("overwrite mismatch with ref bin for %s:\n go:  %q\n ref: %q", outPath, errBuf.String(), refErr)
			}
		}
		after, err := os.ReadFile(input)
		if err != nil || string(after) != original {
			t.Fatalf("source file was modified or unreadable: %q, err=%v", string(after), err)
		}
	}

	if runtime.GOOS == "windows" {
		upper := filepath.Join(dir, "A.TGW")
		var outBuf, errBuf bytes.Buffer
		code := Run([]string{input, "-o", upper}, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
		if code != 1 {
			t.Fatalf("expected exit 1 for case alias, got %d", code)
		}
		if refOut, refErr, refCode, ok := runRefBin(t, nil, input, "-o", upper); ok {
			if refCode != code || refOut != outBuf.String() || refErr != errBuf.String() {
				t.Fatalf("case alias mismatch with ref bin:\n go:  %q\n ref: %q", errBuf.String(), refErr)
			}
		}
	}

	// Verify in-place --convert with a syntax error does NOT truncate the input.
	badConvertRunner := Runner{
		Version: "0.3.0",
		ToTGW: func(src string) (string, error) {
			return "", errs.New(0, "syntax error")
		},
	}
	var errOutBuf, errErrBuf bytes.Buffer
	if code := Run([]string{input, "--convert", "-o", input}, strings.NewReader(""), &errOutBuf, &errErrBuf, badConvertRunner); code != 1 {
		t.Fatalf("failed in-place --convert: code=%d err=%q", code, errErrBuf.String())
	}
	if after, err := os.ReadFile(input); err != nil || string(after) != original {
		t.Fatalf("failed in-place --convert modified source: %q (%v)", string(after), err)
	}

	// Verify in-place --convert IS allowed!
	var outBuf, errBuf bytes.Buffer
	code := Run([]string{input, "--convert", "-o", input}, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("in-place --convert failed: code=%d err=%q", code, errBuf.String())
	}
	converted, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if string(converted) != "canonical:clk: p\n" {
		t.Fatalf("in-place --convert wrote %q", string(converted))
	}
}

func TestInvalidUTF8Rejected(t *testing.T) {
	dir := t.TempDir()
	badFile := filepath.Join(dir, "bad.tgw")
	badBytes := []byte{0xff, 0xfe, '\n'}
	if err := os.WriteFile(badFile, badBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	var outBuf, errBuf bytes.Buffer
	code := Run([]string{badFile}, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
	if code != 1 {
		t.Fatalf("expected code 1 for invalid utf8 file, got %d", code)
	}
	if refOut, refErr, refCode, ok := runRefBin(t, nil, badFile); ok {
		if refCode != code || refOut != outBuf.String() || refErr != errBuf.String() {
			t.Fatalf("invalid UTF-8 file mismatch:\n go:  %q\n ref: %q", errBuf.String(), refErr)
		}
	}

	outBuf.Reset()
	errBuf.Reset()
	code = Run(nil, bytes.NewReader(badBytes), &outBuf, &errBuf, mockRunner())
	if code != 1 {
		t.Fatalf("expected code 1 for invalid utf8 stdin, got %d", code)
	}
	if refOut, refErr, refCode, ok := runRefBin(t, badBytes); ok {
		if refCode != code || refOut != outBuf.String() || refErr != errBuf.String() {
			t.Fatalf("invalid UTF-8 stdin mismatch:\n go:  %q\n ref: %q", errBuf.String(), refErr)
		}
	}
}

func TestDiagnosticsUnicodeBOMTabsControlsAndBounds(t *testing.T) {
	source := "@title test\n时钟: p?\n"
	offset := strings.IndexByte(source, '?')
	result := Diagnostic("clock.tgw", source, offset, "unknown symbol")
	if !strings.HasPrefix(result, "clock.tgw:2:6: unknown symbol\n") {
		t.Fatalf("unexpected header: %q", result)
	}
	if !strings.Contains(result, " 2 | 时钟: p?\n") {
		t.Fatalf("unexpected line snippet: %q", result)
	}
	if !strings.HasSuffix(result, "     ^") {
		t.Fatalf("unexpected caret: %q", result)
	}

	// Bounded excerpt for long line.
	longSrc := strings.Repeat("x", 10000)
	longDiag := Diagnostic("test", longSrc, 9000, "bad value")
	if len(longDiag) >= 300 {
		t.Fatalf("long diagnostic too long: %d bytes", len(longDiag))
	}
	if !strings.Contains(longDiag, "…") {
		t.Fatalf("expected ellipsis in %q", longDiag)
	}

	// BOM-aware diagnostic on line 1 (with ref binary comparison).
	bomSrc := "\ufeffclk: p?\n"
	bomOffset := strings.IndexByte(bomSrc, '?')
	bomRunner := Runner{
		Version: "0.3.0",
		RenderThemed: func(src string, out *[]byte, indent uint8, theme *tgw.Scheme) error {
			return errs.New(bomOffset, "unknown wave symbol '?'; expected p n P N h l H L 0 1 x d u z = 2-9 . | < >")
		},
	}
	var outBuf, errBuf bytes.Buffer
	code := Run([]string{"-"}, strings.NewReader(bomSrc), &outBuf, &errBuf, bomRunner)
	if code != 1 {
		t.Fatalf("expected code 1, got %d", code)
	}
	if refOut, refErr, refCode, ok := runRefBin(t, []byte(bomSrc), "-"); ok {
		if refCode != code || refOut != outBuf.String() || refErr != errBuf.String() {
			t.Fatalf("BOM diagnostic mismatch with ref bin:\n go:  %q\n ref: %q", errBuf.String(), refErr)
		}
	}

	// Tab expansion and control character replacement, plus CRLF trimming.
	tabSrc := "\t\x01a?\r\n"
	tabDiag := Diagnostic("tab.tgw", tabSrc, strings.IndexByte(tabSrc, '?'), "bad")
	wantTab := "tab.tgw:1:4: bad\n 1 |     \uFFFDa?\n   |       ^"
	if tabDiag != wantTab {
		t.Fatalf("tab/ctrl diag = %q, want %q", tabDiag, wantTab)
	}

	// Mid-rune offset clamps back to rune boundary; > len clamps to len.
	midDiag := Diagnostic("u.tgw", "时钟", 1, "mid")
	if !strings.HasPrefix(midDiag, "u.tgw:1:1: mid\n") {
		t.Fatalf("mid-rune diag = %q", midDiag)
	}
	badDiag := Diagnostic("u.tgw", "时\n钟\x80", len("时\n钟"), "bad")
	if !strings.HasPrefix(badDiag, "u.tgw:2:2: bad\n") {
		t.Fatalf("invalid byte diag = %q", badDiag)
	}
	endDiag := Diagnostic("u.tgw", "时钟", 999, "end")
	if !strings.HasPrefix(endDiag, "u.tgw:1:3: end\n") {
		t.Fatalf("end diag = %q", endDiag)
	}

	// Scrolled window (column > 60) with tab inside window.
	scrolledSrc := strings.Repeat("a", 65) + "\t?"
	scrolledDiag := Diagnostic("scroll.tgw", scrolledSrc, strings.IndexByte(scrolledSrc, '?'), "tab")
	// left = 66 - 60 = 6 -> "…" (shown=1, caret=1) + 59 'a's (shown=60, caret=60) + '\t' (4 - 60%4 = 4 spaces, shown=64, caret=64) + '?'
	wantScrolled := "scroll.tgw:1:67: tab\n 1 | …" + strings.Repeat("a", 59) + "    ?\n   | " + strings.Repeat(" ", 64) + "^"
	if scrolledDiag != wantScrolled {
		t.Fatalf("scrolled tab diag:\ngot:  %q\nwant: %q", scrolledDiag, wantScrolled)
	}
}

func TestFileOutputAndErrorPaths(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.tgw")
	outPath := filepath.Join(dir, "out.svg")
	if err := os.WriteFile(inPath, []byte("clk: p\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var outBuf, errBuf bytes.Buffer
	code := Run([]string{inPath, "-o", outPath}, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
	if code != 0 || outBuf.Len() != 0 || errBuf.Len() != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, outBuf.String(), errBuf.String())
	}
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "<svg indent=\"0\">clk: p\n</svg>\n" {
		t.Fatalf("file output = %q", string(got))
	}

	// Missing input file.
	errBuf.Reset()
	code = Run([]string{filepath.Join(dir, "nope.tgw")}, strings.NewReader(""), &outBuf, &errBuf, mockRunner())
	if code != 1 || !strings.HasPrefix(errBuf.String(), "tgw: ") {
		t.Fatalf("missing input: code=%d err=%q", code, errBuf.String())
	}

	// Convert error produces diagnostic.
	errBuf.Reset()
	convErrRunner := Runner{
		Version: "0.3.0",
		ToTGW: func(src string) (string, error) {
			return "", errs.New(5, "bad convert")
		},
	}
	code = Run([]string{"--convert"}, strings.NewReader("clk: ?\n"), &outBuf, &errBuf, convErrRunner)
	if code != 1 || !strings.Contains(errBuf.String(), "<stdin>:1:6: bad convert") {
		t.Fatalf("convert error: code=%d err=%q", code, errBuf.String())
	}

	// Unconfigured callbacks return clean errors instead of panicking.
	errBuf.Reset()
	if code = Run(nil, strings.NewReader("clk: p"), &outBuf, &errBuf, Runner{}); code != 1 {
		t.Fatalf("nil RenderThemed: code=%d", code)
	}
	errBuf.Reset()
	if code = Run([]string{"--convert"}, strings.NewReader("clk: p"), &outBuf, &errBuf, Runner{}); code != 1 {
		t.Fatalf("nil ToTGW: code=%d", code)
	}
	errBuf.Reset()
	if code = Run([]string{"--check"}, strings.NewReader("clk: p"), &outBuf, &errBuf, Runner{}); code != 1 {
		t.Fatalf("nil Check: code=%d", code)
	}
}

func TestStdinStdoutTrailingNewlineAndIndent(t *testing.T) {
	var outBuf, errBuf bytes.Buffer
	code := Run([]string{"-t", "2"}, strings.NewReader("clk: p"), &outBuf, &errBuf, mockRunner())
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("code=%d err=%q", code, errBuf.String())
	}
	want := "<svg indent=\"2\">clk: p</svg>\n"
	if outBuf.String() != want {
		t.Fatalf("got %q, want %q", outBuf.String(), want)
	}

	// Does not double trailing newline if already present.
	r := Runner{
		Version: "0.3.0",
		RenderThemed: func(src string, out *[]byte, indent uint8, theme *tgw.Scheme) error {
			*out = []byte("<svg/>\n")
			return nil
		},
	}
	outBuf.Reset()
	code = Run([]string{"-", "-o", "-"}, strings.NewReader("clk: p"), &outBuf, &errBuf, r)
	if code != 0 || outBuf.String() != "<svg/>\n" {
		t.Fatalf("got code=%d out=%q", code, outBuf.String())
	}
}

func TestBrokenPipeHandledGracefully(t *testing.T) {
	pr, pw := io.Pipe()
	_ = pr.Close()
	var errBuf bytes.Buffer
	code := Run([]string{"--help"}, strings.NewReader(""), pw, &errBuf, mockRunner())
	_ = pw.Close()
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("io.Pipe broken pipe: code=%d err=%q", code, errBuf.String())
	}

	// Real OS pipe closed on read side.
	osR, osW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = osR.Close()
	errBuf.Reset()
	code = Run([]string{"--version"}, strings.NewReader(""), osW, &errBuf, mockRunner())
	_ = osW.Close()
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("os.Pipe broken pipe: code=%d err=%q", code, errBuf.String())
	}
}
