package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/guide"
)

func findRustRefBin(repoRoot string) string {
	if env := os.Getenv("TGW_RUST_REF"); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env
		}
	}
	exe := "tgw"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cand := filepath.Join(repoRoot, "target", "release", exe)
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return ""
}

func buildGoCLI(t *testing.T) string {
	t.Helper()
	exeName := "tgw"
	goBin := "go"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
		goBin = "go.exe"
	}
	if goroot := runtime.GOROOT(); goroot != "" {
		cand := filepath.Join(goroot, "bin", goBin)
		if _, err := os.Stat(cand); err == nil {
			goBin = cand
		}
	}
	bin := filepath.Join(t.TempDir(), exeName)
	cmd := exec.Command(goBin, "build", "-o", bin, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build cmd/tgw: %v\n%s", err, out)
	}
	return bin
}

func runCLI(t *testing.T, bin string, dir string, stdin []byte, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("run %s %v: %v", bin, args, err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

func TestSubprocessCLIAndRustParity(t *testing.T) {
	goBin := buildGoCLI(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repoRoot: %v", err)
	}
	refBin := findRustRefBin(repoRoot)

	// Check --version and -v against tgw.Version.
	for _, flag := range []string{"--version", "-v"} {
		out, errOut, code := runCLI(t, goBin, repoRoot, nil, flag)
		want := tgw.Version + "\n"
		if code != 0 || errOut != "" || out != want {
			t.Fatalf("%s = (%q, %q, %d), want (%q, \"\", 0)", flag, out, errOut, code, want)
		}
	}

	// Check --help and -h.
	for _, flag := range []string{"--help", "-h"} {
		goHelp, goHelpErr, goHelpCode := runCLI(t, goBin, repoRoot, nil, flag)
		if goHelpCode != 0 || goHelpErr != "" || !strings.Contains(goHelp, "Usage: tgw [OPTIONS] [INPUT]") {
			t.Fatalf("%s failed: code=%d err=%q", flag, goHelpCode, goHelpErr)
		}
		if !strings.Contains(goHelp, guide.Examples) {
			t.Fatalf("%s missing shared diagram examples", flag)
		}
		if refBin != "" {
			refHelp, refHelpErr, refHelpCode := runCLI(t, refBin, repoRoot, nil, flag)
			if !strings.HasPrefix(goHelp, refHelp) || goHelpErr != refHelpErr || goHelpCode != refHelpCode {
				t.Fatalf("%s mismatch:\ngo: (%d, %q)\nref: (%d, %q)", flag, goHelpCode, goHelp, refHelpCode, refHelp)
			}
		}
	}

	// Render, indent (0, 2, 255), and --convert across all 4 examples + key fixtures.
	inputs := []string{
		filepath.Join("examples", "transfer.tgw"),
		filepath.Join("examples", "asm.tgw"),
		filepath.Join("examples", "hls.tgw"),
		filepath.Join("examples", "gtl.tgw"),
		filepath.Join("tests", "fixtures", "unicode.tgw"),
		filepath.Join("tests", "fixtures", "markup.tgw"),
		filepath.Join("tests", "fixtures", "ticks.tgw"),
		filepath.Join("tests", "fixtures", "paths.tgw"),
		filepath.Join("tests", "fixtures", "crop.tgw"),
	}
	for _, rel := range inputs {
		for _, args := range [][]string{
			{rel},
			{"-t", "0", rel},
			{"--indent", "2", rel},
			{rel, "--indent=255"},
			{"--convert", rel},
			{rel, "--convert"},
		} {
			goOut, goErr, goCode := runCLI(t, goBin, repoRoot, nil, args...)
			if goCode != 0 || goErr != "" || !strings.HasSuffix(goOut, "\n") {
				t.Fatalf("go CLI failed for %v: code=%d err=%q", args, goCode, goErr)
			}
			if refBin != "" {
				refOut, refErr, refCode := runCLI(t, refBin, repoRoot, nil, args...)
				if goCode != refCode || goErr != refErr || goOut != refOut {
					t.Fatalf("CLI mismatch for %v:\ngo: code=%d err=%q len=%d\nref: code=%d err=%q len=%d",
						args, goCode, goErr, len(goOut), refCode, refErr, len(refOut))
				}
			}
		}
	}

	// Stdin, '-', '-i -', '-o -', and interspersed flags.
	stdinSrc := []byte("@gtl\nnot a -> y\n")
	for _, args := range [][]string{
		nil,
		{"-"},
		{"-i", "-"},
		{"--input=-", "--output=-"},
		{"-t", "+2", "-"},
		{"--convert", "-"},
	} {
		goOut, goErr, goCode := runCLI(t, goBin, repoRoot, stdinSrc, args...)
		if goCode != 0 || goErr != "" || !strings.HasSuffix(goOut, "\n") {
			t.Fatalf("stdin %v failed: code=%d err=%q", args, goCode, goErr)
		}
		if refBin != "" {
			refOut, refErr, refCode := runCLI(t, refBin, repoRoot, stdinSrc, args...)
			if goOut != refOut || goErr != refErr || goCode != refCode {
				t.Fatalf("stdin %v mismatch: go=(%d,%q) ref=(%d,%q)", args, goCode, goErr, refCode, refErr)
			}
		}
	}

	// Flag error parity against Rust ref.
	errCases := [][]string{
		{"a", "b"},
		{"a", "-i", "b"},
		{"-o", "a", "-o", "b"},
		{"--input"},
		{"-i", ""},
		{"--indent="},
		{"--indent", "-1"},
		{"--indent", "-0"},
		{"--indent=256"},
		{"--convert=yes"},
		{"--help=1"},
		{"--version=1"},
		{"--unknown"},
		{"--unknown", "--help"},
		{"--", "a", "-o", "b"},
	}
	for _, args := range errCases {
		goOut, goErr, goCode := runCLI(t, goBin, repoRoot, nil, args...)
		if goCode != 1 || goOut != "" || !strings.HasPrefix(goErr, "tgw: ") {
			t.Fatalf("expected error for %v, got code=%d out=%q err=%q", args, goCode, goOut, goErr)
		}
		if refBin != "" {
			refOut, refErr, refCode := runCLI(t, refBin, repoRoot, nil, args...)
			if goCode != refCode || goOut != refOut || goErr != refErr {
				t.Fatalf("err args %v mismatch:\ngo:  (%d, %q, %q)\nref: (%d, %q, %q)",
					args, goCode, goOut, goErr, refCode, refOut, refErr)
			}
		}
	}
}

func TestSubprocessCheckAndThemes(t *testing.T) {
	bin := buildGoCLI(t)
	dir := t.TempDir()
	const source = "@gtl\nmux sel a b -> y\n"
	report, err := tgw.Check(source)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code := runCLI(t, bin, dir, []byte(source), "--json", "-", "--check")
	if code != 0 || stderr != "" || out != string(want)+"\n" {
		t.Fatalf("check: code=%d stderr=%q stdout=%q, want %s", code, stderr, out, want)
	}

	for _, tc := range []struct {
		args  []string
		theme *tgw.Scheme
	}{
		{[]string{"--theme=light", "-t", "2"}, &tgw.Light},
		{[]string{"--indent=2", "--theme", "dark"}, &tgw.Dark},
	} {
		var svg []byte
		if err := tgw.RenderThemed(source, &svg, 2, tc.theme); err != nil {
			t.Fatal(err)
		}
		out, stderr, code := runCLI(t, bin, dir, []byte(source), tc.args...)
		if code != 0 || stderr != "" || out != string(svg) {
			t.Fatalf("%v: code=%d stderr=%q, stdout does not match RenderThemed", tc.args, code, stderr)
		}
	}

	for _, bad := range []string{
		"@wvf\n时钟: p?\n",
		"@wvf\nclk: p... ; node=.a..\n@edge a->b setup\n",
		"clk: p\x80",
	} {
		_, checkErr := tgw.Check(bad)
		if checkErr == nil {
			t.Fatalf("expected %q to fail validation", bad)
		}
		if err := os.WriteFile(filepath.Join(dir, "bad.tgw"), []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			stdin []byte
			args  []string
		}{
			{[]byte(bad), []string{"--check", "--json"}},
			{nil, []string{"--check", "bad.tgw", "--json"}},
		} {
			out, stderr, code := runCLI(t, bin, dir, tc.stdin, tc.args...)
			var got struct {
				Version int            `json:"version"`
				Error   tgw.Diagnostic `json:"error"`
			}
			if code != 1 || stderr != "" || json.Unmarshal([]byte(out), &got) != nil {
				t.Fatalf("%v on %q: code=%d stderr=%q stdout=%q", tc.args, bad, code, stderr, out)
			}
			if got.Version != tgw.ReportVersion || got.Error != tgw.Diagnose(bad, checkErr) {
				t.Fatalf("%v on %q: unexpected diagnostic %s", tc.args, bad, out)
			}
		}
	}
	out, stderr, code = runCLI(t, bin, dir, []byte("@wvf\n时钟: p?\n"), "--check")
	if code != 1 || out != "" || !strings.HasPrefix(stderr, "tgw: <stdin>:2:6:") {
		t.Fatalf("text diagnostic: code=%d stderr=%q stdout=%q", code, stderr, out)
	}
	out, stderr, code = runCLI(t, bin, dir, nil, "--check", "--json", "missing.tgw")
	if code != 1 || out != "" || !strings.HasPrefix(stderr, "tgw: missing.tgw:") {
		t.Fatalf("read error: code=%d stderr=%q stdout=%q", code, stderr, out)
	}
}

func TestSubprocessBrokenPipeExitsZero(t *testing.T) {
	goBin := buildGoCLI(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repoRoot: %v", err)
	}

	// Generate a large bus diagram (~359 KB SVG) so writing to stdout exceeds pipe
	// buffer capacity and triggers a broken pipe when the reader closes immediately.
	var src strings.Builder
	src.WriteString("data: ")
	for i := 0; i < 1000; i++ {
		src.WriteByte('2' + byte(i%8))
	}
	src.WriteString(" =>")
	for i := 0; i < 1000; i++ {
		src.WriteString(" v")
	}
	src.WriteByte('\n')

	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	// Close the read end before the subprocess writes so stdout is a broken pipe.
	_ = pr.Close()

	cmd := exec.Command(goBin)
	cmd.Dir = repoRoot
	cmd.Stdin = bytes.NewReader([]byte(src.String()))
	cmd.Stdout = pw
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	_ = pw.Close()

	if runErr != nil {
		t.Fatalf("broken pipe subprocess failed: %v (stderr=%q)", runErr, errBuf.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("broken pipe wrote stderr: %q", errBuf.String())
	}
}

func TestSubprocessSafetyInvalidUTF8AliasesSymlinksHardlinksAndConvert(t *testing.T) {
	goBin := buildGoCLI(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repoRoot: %v", err)
	}
	refBin := findRustRefBin(repoRoot)
	tmp := t.TempDir()

	// Invalid UTF-8 rejected for both file and stdin.
	badBytes := []byte{0xff, 0xfe, '\n'}
	badFile := filepath.Join(tmp, "bad.tgw")
	if err := os.WriteFile(badFile, badBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := runCLI(t, goBin, tmp, nil, badFile)
	if code != 1 || !strings.Contains(errOut, "stream did not contain valid UTF-8") {
		t.Fatalf("expected UTF-8 file error, got code=%d err=%q", code, errOut)
	}
	if refBin != "" {
		_, refErr, refCode := runCLI(t, refBin, tmp, nil, badFile)
		if code != refCode || errOut != refErr {
			t.Fatalf("UTF-8 file error mismatch: go=%q ref=%q", errOut, refErr)
		}
	}
	_, errOut, code = runCLI(t, goBin, tmp, badBytes)
	if code != 1 || !strings.Contains(errOut, "stdin: stream did not contain valid UTF-8") {
		t.Fatalf("expected UTF-8 stdin error, got code=%d err=%q", code, errOut)
	}
	if refBin != "" {
		_, refErr, refCode := runCLI(t, refBin, tmp, badBytes)
		if code != refCode || errOut != refErr {
			t.Fatalf("UTF-8 stdin error mismatch: go=%q ref=%q", errOut, refErr)
		}
	}

	// Diagnostics: BOM, Unicode, tabs, control chars, CRLF, and long lines.
	diagFiles := []struct {
		name    string
		content string
		needle  string
	}{
		{"bom_err.tgw", "\ufeff@wvf\r\n波: p?\r\n", "bom_err.tgw:2:5:"},
		{"bom_line1.tgw", "\ufeffclk: p?\n", "bom_line1.tgw:1:8:"},
		{"tabs_ctrl.tgw", "\t\x01a?\r\n", "tabs_ctrl.tgw:1:2:"},
		{"long_line.tgw", "clk: " + strings.Repeat("p", 9000) + "?\n", "long_line.tgw:1:9006:"},
	}
	for _, tc := range diagFiles {
		p := filepath.Join(tmp, tc.name)
		if err := os.WriteFile(p, []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}
		_, goDiag, goCode := runCLI(t, goBin, tmp, nil, tc.name)
		if goCode != 1 || !strings.Contains(goDiag, tc.needle) {
			t.Fatalf("%s: expected %q, got code=%d err=%q", tc.name, tc.needle, goCode, goDiag)
		}
		if refBin != "" {
			_, refDiag, refCode := runCLI(t, refBin, tmp, nil, tc.name)
			if goCode != refCode || goDiag != refDiag {
				t.Fatalf("%s diagnostic mismatch:\ngo:  %q\nref: %q", tc.name, goDiag, refDiag)
			}
		}
	}

	// Self-overwrite protection: direct, ./alias, sub/../alias, hard link, symlink, Windows case alias & trailing dot.
	srcContent := "clk: p...\n"
	srcFile := filepath.Join(tmp, "wave.tgw")
	if err := os.WriteFile(srcFile, []byte(srcContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(tmp, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	aliases := []string{"wave.tgw", "./wave.tgw", filepath.Join("sub", "..", "wave.tgw")}
	hardLink := filepath.Join(tmp, "wave_hard.tgw")
	if err := os.Link(srcFile, hardLink); err == nil {
		aliases = append(aliases, "wave_hard.tgw")
	}
	symLink := filepath.Join(tmp, "wave_sym.tgw")
	if err := os.Symlink(srcFile, symLink); err == nil {
		aliases = append(aliases, "wave_sym.tgw")
	}
	if runtime.GOOS == "windows" {
		aliases = append(aliases, "WAVE.TGW", "wave.tgw.")
	}

	for _, outAlias := range aliases {
		_, errOut, code = runCLI(t, goBin, tmp, nil, "wave.tgw", "-o", outAlias)
		if code != 1 || !strings.Contains(errOut, "the output would overwrite the diagram") {
			t.Fatalf("expected overwrite rejection for %q, got code=%d err=%q", outAlias, code, errOut)
		}
		if refBin != "" {
			_, refErr, refCode := runCLI(t, refBin, tmp, nil, "wave.tgw", "-o", outAlias)
			if code != refCode || errOut != refErr {
				t.Fatalf("overwrite rejection mismatch for %q:\ngo:  %q\nref: %q", outAlias, errOut, refErr)
			}
		}
		after, err := os.ReadFile(srcFile)
		if err != nil || string(after) != srcContent {
			t.Fatalf("source file modified after rejected overwrite %q: %q (%v)", outAlias, after, err)
		}
	}

	// Also verify symlink -> real file direction if symlink succeeded.
	if _, err := os.Lstat(symLink); err == nil {
		_, errOut, code = runCLI(t, goBin, tmp, nil, "wave_sym.tgw", "-o", "wave.tgw")
		if code != 1 || !strings.Contains(errOut, "the output would overwrite the diagram") {
			t.Fatalf("expected symlink->source overwrite rejection, got code=%d err=%q", code, errOut)
		}
	}

	// In-place --convert with syntax error must NOT truncate the input file.
	badSrc := "clk: p?\n"
	badInPlace := filepath.Join(tmp, "bad_inplace.tgw")
	if err := os.WriteFile(badInPlace, []byte(badSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code = runCLI(t, goBin, tmp, nil, "bad_inplace.tgw", "--convert", "-o", "bad_inplace.tgw")
	if code != 1 || errOut == "" {
		t.Fatalf("expected syntax error on bad in-place --convert, got code=%d err=%q", code, errOut)
	}
	if after, err := os.ReadFile(badInPlace); err != nil || string(after) != badSrc {
		t.Fatalf("failed in-place --convert modified file: %q (%v)", after, err)
	}

	// In-place --convert MUST succeed and preserve canonical output.
	_, errOut, code = runCLI(t, goBin, tmp, nil, "wave.tgw", "--convert", "-o", "wave.tgw")
	if code != 0 || errOut != "" {
		t.Fatalf("in-place --convert failed: code=%d err=%q", code, errOut)
	}
	converted, err := os.ReadFile(srcFile)
	if err != nil || !strings.HasPrefix(string(converted), "@wvf\n") {
		t.Fatalf("unexpected in-place --convert result: %q (%v)", converted, err)
	}

	// '--' before dash-prefixed filename.
	dashFile := filepath.Join(tmp, "-dash.tgw")
	if err := os.WriteFile(dashFile, []byte("clk: p...\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dashOut, errOut, code := runCLI(t, goBin, tmp, nil, "--", "-dash.tgw")
	if code != 0 || errOut != "" || !strings.HasSuffix(dashOut, "</svg>\n") {
		t.Fatalf("'-- -dash.tgw' failed: code=%d err=%q", code, errOut)
	}
	if refBin != "" {
		refOut, refErr, refCode := runCLI(t, refBin, tmp, nil, "--", "-dash.tgw")
		if code != refCode || errOut != refErr || dashOut != refOut {
			t.Fatalf("'-- -dash.tgw' mismatch with ref bin")
		}
	}
}
