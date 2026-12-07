package tgw_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

const refOutRoot = `C:\Users\maxsu\.gemini\antigravity-cli\brain\a4d5046f-e9d5-451d-9f62-ddab1d328ee2\scratch\ref_out`

func collectTGWFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, dir := range []string{filepath.Join("tests", "fixtures"), "examples"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".tgw") {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	if len(files) != 75 {
		t.Fatalf("expected 75 .tgw inputs (71 fixtures + 4 examples), got %d", len(files))
	}
	return files
}

func refStemFor(rel string) string {
	return strings.TrimSuffix(filepath.ToSlash(rel), ".tgw")
}

func TestCheckedInSnapshotsParity(t *testing.T) {
	snapshots := []string{
		"step4", "arcs", "arcs1", "clocks", "gaps", "bundles", "marks", "precision",
		"alphabet", "ticks", "spans", "markup", "unicode", "crop", "paths", "empty",
		"groups", "names", "asm",
	}
	for _, name := range snapshots {
		t.Run("fixtures/"+name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("tests", "fixtures", name+".tgw"))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			want, err := os.ReadFile(filepath.Join("tests", "fixtures", name+".svg"))
			if err != nil {
				t.Fatalf("read snapshot: %v", err)
			}
			got, err := tgw.Render(string(raw))
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if got != strings.TrimSuffix(string(want), "\n") {
				t.Fatalf("snapshot %s mismatch", name)
			}
		})
	}
	for _, name := range []string{"transfer", "asm", "hls", "gtl"} {
		t.Run("examples/"+name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("examples", name+".tgw"))
			if err != nil {
				t.Fatalf("read example: %v", err)
			}
			want, err := os.ReadFile(filepath.Join("examples", name+".svg"))
			if err != nil {
				t.Fatalf("read example snapshot: %v", err)
			}
			got, err := tgw.Render(string(raw))
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if got != strings.TrimSuffix(string(want), "\n") {
				t.Fatalf("example snapshot %s mismatch", name)
			}
		})
	}
}

func TestAll75FixturesAndExamplesParityThroughRootAPI(t *testing.T) {
	if _, err := os.Stat(refOutRoot); err != nil {
		t.Skipf("reference output dir unavailable: %v", err)
	}
	files := collectTGWFiles(t)
	for _, path := range files {
		rel := path
		t.Run(filepath.ToSlash(rel), func(t *testing.T) {
			raw, err := os.ReadFile(rel)
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			source := string(raw)

			stem := refStemFor(rel)
			wantSVGBytes, err := os.ReadFile(filepath.Join(refOutRoot, filepath.FromSlash(stem)+".svg"))
			if err != nil {
				t.Fatalf("read ref svg: %v", err)
			}
			wantSVG := strings.TrimSuffix(string(wantSVGBytes), "\n")

			wantIndent2Bytes, err := os.ReadFile(filepath.Join(refOutRoot, filepath.FromSlash(stem)+".indent2.svg"))
			if err != nil {
				t.Fatalf("read ref indent2 svg: %v", err)
			}
			wantIndent2 := string(wantIndent2Bytes)

			wantConvertBytes, err := os.ReadFile(filepath.Join(refOutRoot, filepath.FromSlash(stem)+".convert.tgw"))
			if err != nil {
				t.Fatalf("read ref convert tgw: %v", err)
			}
			wantConvert := string(wantConvertBytes)

			// 1. One-shot Render and ToTGW.
			gotSVG, err := tgw.Render(source)
			if err != nil {
				t.Fatalf("tgw.Render: %v", err)
			}
			if gotSVG != wantSVG {
				t.Fatalf("Render mismatch (got %d B, want %d B)", len(gotSVG), len(wantSVG))
			}

			gotConvert, err := tgw.ToTGW(source)
			if err != nil {
				t.Fatalf("tgw.ToTGW: %v", err)
			}
			if gotConvert != wantConvert {
				t.Fatalf("ToTGW mismatch:\ngot:\n%s\nwant:\n%s", gotConvert, wantConvert)
			}

			// 2. Diagram reuse across compact, indent=2, dark, and ToTGW.
			d, err := tgw.Parse(source)
			if err != nil {
				t.Fatalf("tgw.Parse: %v", err)
			}
			if d.ToTGW() != wantConvert {
				t.Fatalf("Diagram.ToTGW mismatch")
			}

			var out []byte
			out = append(out, "junk"...)
			if err := d.RenderOpts(&out, 2); err != nil {
				t.Fatalf("Diagram.RenderOpts(2): %v", err)
			}
			if string(out) != wantIndent2 {
				t.Fatalf("RenderOpts(2) mismatch (got %d B, want %d B)", len(out), len(wantIndent2))
			}

			if err := d.RenderInto(&out); err != nil {
				t.Fatalf("Diagram.RenderInto: %v", err)
			}
			if string(out) != wantSVG {
				t.Fatalf("RenderInto after RenderOpts mismatch")
			}

			// Format idempotence and render equivalence.
			reconverted, err := tgw.ToTGW(gotConvert)
			if err != nil {
				t.Fatalf("ToTGW(ToTGW): %v", err)
			}
			if reconverted != gotConvert {
				t.Fatalf("ToTGW not idempotent")
			}
			rerendered, err := tgw.Render(gotConvert)
			if err != nil {
				t.Fatalf("Render(ToTGW): %v", err)
			}
			if rerendered != wantSVG {
				t.Fatalf("Render(ToTGW) != Render(source)")
			}
		})
	}
}

func TestRetainedDiagramsShareLayoutConcurrentlyWithoutSharingPaletteOrOutput(t *testing.T) {
	for _, name := range []string{"transfer", "asm", "hls", "gtl"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("examples", name+".tgw"))
			if err != nil {
				t.Fatalf("read example: %v", err)
			}
			expectedRaw, err := os.ReadFile(filepath.Join("examples", name+".svg"))
			if err != nil {
				t.Fatalf("read example svg: %v", err)
			}
			expected := bytes.TrimSpace(expectedRaw)

			diagram, err := tgw.Parse(string(raw))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			// Prepare in dark first: cached layout must not bake the dark palette.
			var dark []byte
			if err := diagram.RenderThemed(&dark, 0, &tgw.Dark); err != nil {
				t.Fatalf("RenderThemed(Dark): %v", err)
			}
			if !bytes.Contains(dark, []byte(`fill="#10151f"`)) {
				t.Fatalf("dark render missing dark paper color")
			}
			if bytes.Equal(dark, expected) {
				t.Fatalf("dark render unexpectedly matched light render")
			}

			const workers = 8
			var wg sync.WaitGroup
			errsCh := make(chan error, workers*2)
			for i := 0; i < workers; i++ {
				wg.Add(2)
				go func() {
					defer wg.Done()
					got, err := diagram.Render()
					if err != nil {
						errsCh <- err
						return
					}
					if !bytes.Equal([]byte(got), expected) {
						errsCh <- errors.New("concurrent light render mismatch")
					}
				}()
				go func() {
					defer wg.Done()
					out := []byte("old output")
					if err := diagram.RenderThemed(&out, 0, &scheme.Dark); err != nil {
						errsCh <- err
						return
					}
					if !bytes.Equal(out, dark) {
						errsCh <- errors.New("concurrent dark render mismatch")
					}
				}()
			}
			wg.Wait()
			close(errsCh)
			for err := range errsCh {
				t.Fatal(err)
			}
		})
	}
}

func TestBOMAwareErrorsAndDelayedLayoutFailureClearsOut(t *testing.T) {
	// Delayed wave layout failure after successful Parse.
	delayedSrc := "\ufeff@tick 1e308 1e308\nclk: p...\n"
	diagram, err := tgw.Parse(delayedSrc)
	if err != nil {
		t.Fatalf("expected Parse to succeed for delayed layout error, got %v", err)
	}
	for i := 0; i < 3; i++ {
		out := []byte("old output")
		err := diagram.RenderInto(&out)
		if err == nil {
			t.Fatalf("expected delayed render error on attempt %d", i)
		}
		if len(out) != 0 {
			t.Fatalf("expected out to be cleared on error, got %q", out)
		}
		var terr *tgw.Error
		if !errors.As(err, &terr) || terr.Offset != 3 {
			t.Fatalf("expected *tgw.Error at offset 3, got %v", err)
		}
	}

	// Parse errors with BOM across all 4 diagram types.
	sources := []string{
		"@wvf\r\n波: p?\r\n",
		"@asm\nidle:\n  > missing\n",
		"@hls\n0:\n  + a b -> s\n  * s c -> y\n",
		"@gtl\nnot a b -> y\n",
	}
	for _, src := range sources {
		withBOM := "\ufeff" + src
		_, errPlain := tgw.Render(src)
		_, errBOM := tgw.Render(withBOM)
		var pErr, bErr *tgw.Error
		if !errors.As(errPlain, &pErr) || !errors.As(errBOM, &bErr) {
			t.Fatalf("expected *tgw.Error for %q: plain=%v bom=%v", src, errPlain, errBOM)
		}
		if bErr.Offset != pErr.Offset+3 || bErr.Message != pErr.Message {
			t.Fatalf("BOM offset mismatch for %q: plain=%+v bom=%+v", src, pErr, bErr)
		}
		if !utf8.RuneStart(withBOM[bErr.Offset]) && bErr.Offset != len(withBOM) {
			t.Fatalf("BOM error offset %d is not a UTF-8 rune boundary in %q", bErr.Offset, withBOM)
		}
	}

	// Custom scheme and TextWidth re-export check.
	custom := tgw.Light
	custom.Paper = "#123456"
	var out []byte
	if err := tgw.RenderThemed("clk: p...", &out, 0, &custom); err != nil {
		t.Fatalf("RenderThemed custom: %v", err)
	}
	if !bytes.Contains(out, []byte(`fill="#123456"`)) {
		t.Fatalf("custom scheme paper color missing in %s", out)
	}
	if tgw.TextWidth("clock", 12) <= 0 {
		t.Fatalf("TextWidth returned non-positive")
	}
	if tgw.Version != "1.0.0" {
		t.Fatalf("Version = %q, want 1.0.0", tgw.Version)
	}
}
