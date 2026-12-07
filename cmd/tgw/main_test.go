package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const refBinPath = `C:\Users\maxsu\.gemini\antigravity-cli\brain\a4d5046f-e9d5-451d-9f62-ddab1d328ee2\scratch\ref_bin\tgw.exe`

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

func TestSubprocessParityWithRustCLI(t *testing.T) {
	goBin := buildGoCLI(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repoRoot: %v", err)
	}

	// Check --version and --help directly.
	out, errOut, code := runCLI(t, goBin, repoRoot, nil, "--version")
	if code != 0 || errOut != "" || out != "1.0.0\n" {
		t.Fatalf("--version = (%q, %q, %d)", out, errOut, code)
	}

	_, hasRef := os.Stat(refBinPath)
	if hasRef == nil {
		refHelp, refHelpErr, refHelpCode := runCLI(t, refBinPath, repoRoot, nil, "--help")
		goHelp, goHelpErr, goHelpCode := runCLI(t, goBin, repoRoot, nil, "--help")
		if goHelp != refHelp || goHelpErr != refHelpErr || goHelpCode != refHelpCode {
			t.Fatalf("--help mismatch:\ngo: (%d, %q)\nref: (%d, %q)", goHelpCode, goHelp, refHelpCode, refHelp)
		}
	}

	examples := []string{
		filepath.Join("examples", "transfer.tgw"),
		filepath.Join("examples", "asm.tgw"),
		filepath.Join("examples", "hls.tgw"),
		filepath.Join("examples", "gtl.tgw"),
		filepath.Join("tests", "fixtures", "unicode.tgw"),
		filepath.Join("tests", "fixtures", "markup.tgw"),
	}
	for _, rel := range examples {
		if hasRef != nil {
			continue
		}
		for _, extra := range [][]string{
			{rel},
			{"--indent", "2", rel},
			{"--convert", rel},
		} {
			refOut, refErr, refCode := runCLI(t, refBinPath, repoRoot, nil, extra...)
			goOut, goErr, goCode := runCLI(t, goBin, repoRoot, nil, extra...)
			if goCode != refCode || goErr != refErr || goOut != refOut {
				t.Fatalf("CLI mismatch for %v:\ngo: code=%d err=%q len=%d\nref: code=%d err=%q len=%d",
					extra, goCode, goErr, len(goOut), refCode, refErr, len(refOut))
			}
		}
	}

	// Stdin and '-' handling.
	stdinSrc := []byte("@gtl\nnot a -> y\n")
	goOut, goErr, goCode := runCLI(t, goBin, repoRoot, stdinSrc, "-")
	if goCode != 0 || goErr != "" || !strings.HasSuffix(goOut, "</svg>\n") {
		t.Fatalf("stdin '-' failed: code=%d err=%q", goCode, goErr)
	}
	if hasRef == nil {
		refOut, refErr, refCode := runCLI(t, refBinPath, repoRoot, stdinSrc)
		goNoArgOut, goNoArgErr, goNoArgCode := runCLI(t, goBin, repoRoot, stdinSrc)
		if goNoArgOut != refOut || goNoArgErr != refErr || goNoArgCode != refCode {
			t.Fatalf("stdin omitted mismatch: go=(%d,%q) ref=(%d,%q)", goNoArgCode, goNoArgErr, refCode, refErr)
		}
	}
}

func TestSubprocessSafetyInvalidUTF8AliasesSymlinksHardlinksAndConvert(t *testing.T) {
	goBin := buildGoCLI(t)
	tmp := t.TempDir()

	// Invalid UTF-8 rejected.
	badFile := filepath.Join(tmp, "bad.tgw")
	if err := os.WriteFile(badFile, []byte{0xff, 0xfe, '\n'}, 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := runCLI(t, goBin, tmp, nil, badFile)
	if code == 0 || !strings.Contains(errOut, "UTF-8") {
		t.Fatalf("expected UTF-8 error, got code=%d err=%q", code, errOut)
	}

	// BOM + Unicode line/col diagnostic matches Rust binary.
	bomErrFile := filepath.Join(tmp, "bom_err.tgw")
	if err := os.WriteFile(bomErrFile, []byte("\ufeff@wvf\r\n波: p?\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, goDiag, goCode := runCLI(t, goBin, tmp, nil, "bom_err.tgw")
	if goCode != 1 || !strings.Contains(goDiag, "bom_err.tgw:2:5:") {
		t.Fatalf("expected bom_err.tgw:2:5: diagnostic, got code=%d err=%q", goCode, goDiag)
	}
	if _, err := os.Stat(refBinPath); err == nil {
		_, refDiag, refCode := runCLI(t, refBinPath, tmp, nil, "bom_err.tgw")
		if goCode != refCode || goDiag != refDiag {
			t.Fatalf("diagnostic mismatch: go=%q ref=%q", goDiag, refDiag)
		}
	}

	// Self-overwrite protection: direct alias, ./alias, hard link, Windows case alias.
	srcContent := "clk: p...\n"
	srcFile := filepath.Join(tmp, "wave.tgw")
	if err := os.WriteFile(srcFile, []byte(srcContent), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code = runCLI(t, goBin, tmp, nil, "wave.tgw", "-o", "./wave.tgw")
	if code == 0 || errOut == "" {
		t.Fatalf("expected alias overwrite rejection, got code=%d err=%q", code, errOut)
	}

	hardLink := filepath.Join(tmp, "wave_hard.tgw")
	if err := os.Link(srcFile, hardLink); err == nil {
		_, errOut, code = runCLI(t, goBin, tmp, nil, "wave.tgw", "-o", "wave_hard.tgw")
		if code == 0 || errOut == "" {
			t.Fatalf("expected hardlink overwrite rejection, got code=%d err=%q", code, errOut)
		}
	}

	if runtime.GOOS == "windows" {
		_, errOut, code = runCLI(t, goBin, tmp, nil, "wave.tgw", "-o", "WAVE.TGW")
		if code == 0 || errOut == "" {
			t.Fatalf("expected Windows case alias overwrite rejection, got code=%d err=%q", code, errOut)
		}
	}

	symLink := filepath.Join(tmp, "wave_sym.tgw")
	if err := os.Symlink(srcFile, symLink); err == nil {
		_, errOut, code = runCLI(t, goBin, tmp, nil, "wave.tgw", "-o", "wave_sym.tgw")
		if code == 0 || errOut == "" {
			t.Fatalf("expected symlink overwrite rejection, got code=%d err=%q", code, errOut)
		}
	}

	// Verify source file was NOT truncated by any of those attempts.
	after, err := os.ReadFile(srcFile)
	if err != nil || string(after) != srcContent {
		t.Fatalf("source file modified after rejected overwrite: %q (%v)", after, err)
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
}
