package tgw_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

func findRustRefBin() string {
	if env := os.Getenv("TGW_RUST_REF"); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env
		}
	}
	exe := "tgw"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cand := filepath.Join("target", "release", exe)
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return ""
}

func runRustRef(t *testing.T, bin string, stdin []byte, args ...string) (stdout, stderr []byte, exitCode int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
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
			t.Fatalf("exec %s %v: %v", bin, args, err)
		}
	}
	return outBuf.Bytes(), errBuf.Bytes(), exitCode
}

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

func svgDimension(t *testing.T, svg, attr string) float64 {
	t.Helper()
	key := attr + `="`
	idx := strings.Index(svg, key)
	if idx < 0 {
		t.Fatalf("missing attribute %s in SVG", attr)
	}
	rest := svg[idx+len(key):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		t.Fatalf("unterminated attribute %s", attr)
	}
	v, err := strconv.ParseFloat(rest[:end], 64)
	if err != nil {
		t.Fatalf("parse %s=%q: %v", attr, rest[:end], err)
	}
	return v
}

func assertWellFormedSVG(t *testing.T, name, svg string) {
	t.Helper()
	trimmed := strings.TrimSuffix(svg, "\n")
	if !strings.HasPrefix(trimmed, "<svg ") {
		t.Fatalf("%s: does not start with <svg ", name)
	}
	if !strings.HasSuffix(trimmed, "</svg>") {
		t.Fatalf("%s: does not end with </svg>", name)
	}
	if strings.Contains(svg, "</svg ") {
		t.Fatalf("%s: malformed closing </svg tag", name)
	}
	if !strings.Contains(svg, `viewBox="0 0 `) {
		t.Fatalf("%s: missing viewBox", name)
	}
	w := svgDimension(t, svg, "width")
	h := svgDimension(t, svg, "height")
	if !(w > 0 && h > 0) {
		t.Fatalf("%s: non-positive dimensions %gx%g", name, w, h)
	}
	ids := make(map[string]struct{})
	rest := svg
	for {
		idx := strings.Index(rest, `id="`)
		if idx < 0 {
			break
		}
		rest = rest[idx+4:]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			t.Fatalf("%s: unterminated id attribute", name)
		}
		id := rest[:end]
		if _, dup := ids[id]; dup {
			t.Fatalf("%s: duplicate id %q", name, id)
		}
		ids[id] = struct{}{}
		rest = rest[end+1:]
	}
	rest = svg
	for {
		idx := strings.Index(rest, "url(#")
		if idx < 0 {
			break
		}
		rest = rest[idx+5:]
		end := strings.IndexAny(rest, `"')`)
		if end < 0 {
			t.Fatalf("%s: unterminated url(#...)", name)
		}
		ref := rest[:end]
		if strings.HasPrefix(ref, "tgw-") {
			if _, ok := ids[ref]; !ok {
				t.Fatalf("%s: unresolved url(#%s)", name, ref)
			}
		}
		rest = rest[end+1:]
	}
}

func assertIntegerGeometry(t *testing.T, name, svg string) {
	t.Helper()
	for _, part := range strings.Split(svg, "<rect ")[1:] {
		tag, _, _ := strings.Cut(part, ">")
		for _, key := range []string{`x="`, `y="`, `width="`, `height="`} {
			_, rest, ok := strings.Cut(tag, key)
			if !ok {
				continue
			}
			num, _, _ := strings.Cut(rest, `"`)
			if _, err := strconv.ParseInt(num, 10, 64); err != nil {
				t.Fatalf("%s: non-integer rect %s%s", name, key, num)
			}
		}
	}
	for _, part := range strings.Split(svg, "<polygon ")[1:] {
		tag, _, _ := strings.Cut(part, ">")
		_, rest, ok := strings.Cut(tag, `points="`)
		if !ok {
			continue
		}
		pts, _, _ := strings.Cut(rest, `"`)
		for _, pair := range strings.Fields(pts) {
			for _, num := range strings.Split(pair, ",") {
				if _, err := strconv.ParseInt(num, 10, 64); err != nil {
					t.Fatalf("%s: non-integer polygon point %s", name, num)
				}
			}
		}
	}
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
				t.Fatalf("snapshot %s mismatch (got %d B, want %d B)", name, len(got), len(want))
			}
			assertWellFormedSVG(t, name, got)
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
				t.Fatalf("example snapshot %s mismatch (got %d B, want %d B)", name, len(got), len(want))
			}
			assertWellFormedSVG(t, "examples/"+name, got)
		})
	}
}

func TestAll75FixturesAndExamplesInvariants(t *testing.T) {
	files := collectTGWFiles(t)
	custom := tgw.Light
	custom.Paper = "#123456"

	for _, rel := range files {
		slash := filepath.ToSlash(rel)
		t.Run(slash, func(t *testing.T) {
			raw, err := os.ReadFile(rel)
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			source := string(raw)
			if strings.Contains(source, "\r") {
				t.Fatalf("%s checked out with CRLF", rel)
			}

			// 1. Compact light render + well-formedness.
			svg, err := tgw.Render(source)
			if err != nil {
				t.Fatalf("tgw.Render: %v", err)
			}
			assertWellFormedSVG(t, slash, svg)
			report, err := tgw.Check(source)
			if err != nil || report.Version != tgw.ReportVersion || report.Bytes != len(svg) ||
				!strings.Contains(strings.SplitN(svg, ">", 2)[0], fmt.Sprintf(`width="%g" height="%g"`, report.Width, report.Height)) {
				t.Fatalf("Check disagrees with %d-byte SVG: %+v, %v", len(svg), report, err)
			}
			if strings.Contains(slash, "/asm/") || strings.Contains(slash, "/hls/") || strings.Contains(slash, "/gtl/") ||
				slash == "tests/fixtures/asm.tgw" || slash == "examples/asm.tgw" ||
				slash == "examples/hls.tgw" || slash == "examples/gtl.tgw" {
				assertIntegerGeometry(t, slash, svg)
			}

			// 2. Canonical format, idempotence, and identical SVG before/after format.
			canon, err := tgw.ToTGW(source)
			if err != nil {
				t.Fatalf("tgw.ToTGW: %v", err)
			}
			canonTwice, err := tgw.ToTGW(canon)
			if err != nil {
				t.Fatalf("ToTGW(ToTGW): %v", err)
			}
			if canonTwice != canon {
				t.Fatalf("ToTGW not idempotent:\nfirst:\n%s\nsecond:\n%s", canon, canonTwice)
			}
			rerendered, err := tgw.Render(canon)
			if err != nil {
				t.Fatalf("Render(ToTGW): %v", err)
			}
			if rerendered != svg {
				t.Fatalf("Render(ToTGW) != Render(source) (%d B vs %d B)", len(rerendered), len(svg))
			}

			// 3. CRLF and leading BOM equivalence.
			crlf := strings.ReplaceAll(source, "\n", "\r\n")
			crlfSVG, err := tgw.Render(crlf)
			if err != nil {
				t.Fatalf("Render(CRLF): %v", err)
			}
			if crlfSVG != svg {
				t.Fatalf("CRLF render mismatch")
			}
			crlfCanon, err := tgw.ToTGW(crlf)
			if err != nil || crlfCanon != canon {
				t.Fatalf("CRLF ToTGW mismatch: err=%v", err)
			}

			bomSVG, err := tgw.Render("\ufeff" + source)
			if err != nil || bomSVG != svg {
				t.Fatalf("BOM render mismatch: err=%v", err)
			}
			bomCanon, err := tgw.ToTGW("\ufeff" + source)
			if err != nil || bomCanon != canon {
				t.Fatalf("BOM ToTGW mismatch: err=%v", err)
			}

			// 4. Retained Diagram reuse across indent 0/1/2/255, Light, Dark, Custom.
			d, err := tgw.Parse(source)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if d.ToTGW() != canon {
				t.Fatalf("Diagram.ToTGW mismatch")
			}
			var buf []byte
			for _, indent := range []uint8{0, 1, 2, 255} {
				buf = append(buf[:0], "junk"...)
				if err := d.RenderOpts(&buf, indent); err != nil {
					t.Fatalf("RenderOpts(%d): %v", indent, err)
				}
				assertWellFormedSVG(t, fmt.Sprintf("%s[indent=%d]", slash, indent), string(buf))
				if indent == 0 && string(buf) != svg {
					t.Fatalf("RenderOpts(0) != Render")
				}
				if indent > 0 && !bytes.Contains(buf, []byte("\n")) {
					t.Fatalf("RenderOpts(%d) missing newlines", indent)
				}
			}

			var dark []byte
			if err := d.RenderThemed(&dark, 0, &tgw.Dark); err != nil {
				t.Fatalf("RenderThemed(Dark): %v", err)
			}
			assertWellFormedSVG(t, slash+"[dark]", string(dark))
			if !bytes.Contains(dark, []byte(tgw.Dark.Paper)) {
				t.Fatalf("dark render missing dark paper token %s", tgw.Dark.Paper)
			}
			if bytes.Count(dark, []byte("<rect ")) != strings.Count(svg, "<rect ") {
				t.Fatalf("dark render changed <rect count")
			}

			var custBuf []byte
			if err := d.RenderThemed(&custBuf, 0, &custom); err != nil {
				t.Fatalf("RenderThemed(custom): %v", err)
			}
			if !bytes.Contains(custBuf, []byte("#123456")) {
				t.Fatalf("custom scheme paper missing")
			}

			// Re-render light into reused buffer after dark/custom/indented.
			if err := d.RenderInto(&buf); err != nil {
				t.Fatalf("RenderInto after themed: %v", err)
			}
			if string(buf) != svg {
				t.Fatalf("RenderInto after themed mismatch")
			}
		})
	}
}

func TestDifferentialAgainstRustReference(t *testing.T) {
	refBin := findRustRefBin()
	if refBin == "" {
		t.Skip("Rust reference binary not built (set TGW_RUST_REF or run `cargo build --locked --release`)")
	}
	files := collectTGWFiles(t)
	for _, rel := range files {
		slash := filepath.ToSlash(rel)
		t.Run(slash, func(t *testing.T) {
			raw, err := os.ReadFile(rel)
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			source := string(raw)

			// Compact SVG
			refCompact, refErr, refCode := runRustRef(t, refBin, raw)
			if refCode != 0 || len(refErr) != 0 {
				t.Fatalf("rust ref compact failed: code=%d err=%q", refCode, refErr)
			}
			gotCompact, err := tgw.Render(source)
			if err != nil {
				t.Fatalf("go Render: %v", err)
			}
			if gotCompact+"\n" != string(refCompact) {
				t.Fatalf("compact SVG mismatch vs Rust (go=%dB rust=%dB)", len(gotCompact)+1, len(refCompact))
			}

			// Indent 2 & 255
			for _, indent := range []uint8{2, 255} {
				refInd, refErr, refCode := runRustRef(t, refBin, raw, "--indent", strconv.Itoa(int(indent)))
				if refCode != 0 || len(refErr) != 0 {
					t.Fatalf("rust ref indent=%d failed: code=%d err=%q", indent, refCode, refErr)
				}
				var gotInd []byte
				if err := tgw.RenderOpts(source, &gotInd, indent); err != nil {
					t.Fatalf("go RenderOpts(%d): %v", indent, err)
				}
				got := string(gotInd)
				if !strings.HasSuffix(got, "\n") {
					got += "\n"
				}
				if got != string(refInd) {
					t.Fatalf("indent=%d SVG mismatch vs Rust (go=%dB rust=%dB)", indent, len(got), len(refInd))
				}
			}

			// --convert
			refConv, refErr, refCode := runRustRef(t, refBin, raw, "--convert")
			if refCode != 0 || len(refErr) != 0 {
				t.Fatalf("rust ref --convert failed: code=%d err=%q", refCode, refErr)
			}
			gotConv, err := tgw.ToTGW(source)
			if err != nil {
				t.Fatalf("go ToTGW: %v", err)
			}
			wantConv := string(refConv)
			if !strings.HasSuffix(gotConv, "\n") {
				gotConv += "\n"
			}
			if gotConv != wantConv {
				t.Fatalf("ToTGW mismatch vs Rust:\ngo:\n%s\nrust:\n%s", gotConv, wantConv)
			}
		})
	}
}

func TestWaveEdgeCasesAndHandoffSection2(t *testing.T) {
	// Long 10,000-cycle clock is constant paint.
	shortClk, err := tgw.Render("clk: p...")
	if err != nil {
		t.Fatal(err)
	}
	longClk, err := tgw.Render("clk: p" + strings.Repeat(".", 9999))
	if err != nil {
		t.Fatal(err)
	}
	if len(longClk) >= 8000 || strings.Contains(longClk, "<use") || !strings.Contains(longClk, "H400000") {
		t.Fatalf("long clock unexpected size/markup: len=%d", len(longClk))
	}
	for _, tag := range []string{"<pattern", "<rect", "<path"} {
		if strings.Count(shortClk, tag) != strings.Count(longClk, tag) {
			t.Fatalf("long clock %s count changed: short=%d long=%d", tag, strings.Count(shortClk, tag), strings.Count(longClk, tag))
		}
	}

	// Long 10,000-cycle hold is one stroke.
	longHold, err := tgw.Render("held: 1" + strings.Repeat(".", 9999))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(longHold, "H400000") != 1 {
		t.Fatalf("long hold expected single H400000 stroke")
	}

	// Handoff §2: 100,000-cycle clock with and without `; node=A` must be byte-identical.
	clk100k := "clk: p" + strings.Repeat(".", 99999) + "\n"
	clk100kNodeA := "clk: p" + strings.Repeat(".", 99999) + " ; node=A\n"
	svgPlain, err := tgw.Render(clk100k)
	if err != nil {
		t.Fatal(err)
	}
	svgNodeA, err := tgw.Render(clk100kNodeA)
	if err != nil {
		t.Fatal(err)
	}
	if svgPlain != svgNodeA {
		t.Fatalf("100k clock with ; node=A diverged from plain (%d B vs %d B)", len(svgNodeA), len(svgPlain))
	}

	// Handoff §2 node edge cases: visible lowercase node, node beyond wave,
	// fractional phase with node, edge crossing crop.
	for _, tc := range []struct {
		name   string
		src    string
		needle string
	}{
		{"visible_lowercase_node", "clk: p... ; node=.a..\n", ">a<"},
		{"node_beyond_wave", "clk: p ; node=.....a\n", ">a<"},
		{"fractional_phase_node", "clk: p... ; phase=0.25 ; node=.a.b\n@edge a~>b hi\n", ">hi<"},
		{"edge_crossing_crop", "@bounds 1 3\nclk: p..... ; node=a....b\n@edge a~>b cross\n", ">cross<"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tgw.Render(tc.src)
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			assertWellFormedSVG(t, tc.name, got)
			if !strings.Contains(got, tc.needle) {
				t.Fatalf("missing %q in SVG", tc.needle)
			}
			canon, err := tgw.ToTGW(tc.src)
			if err != nil {
				t.Fatalf("ToTGW: %v", err)
			}
			rerendered, err := tgw.Render(canon)
			if err != nil || rerendered != got {
				t.Fatalf("format round-trip mismatch: err=%v", err)
			}
		})
	}

	// Fractional and negative phase canvas extents.
	plain, _ := tgw.Render("clk: p...")
	delayed, _ := tgw.Render("clk: p... ; phase=-0.25")
	advanced, _ := tgw.Render("clk: p... ; phase=0.125")
	if svgDimension(t, delayed, "width")-svgDimension(t, plain, "width") != 10 {
		t.Fatalf("delayed width delta != 10")
	}
	if svgDimension(t, plain, "width")-svgDimension(t, advanced, "width") != 5 {
		t.Fatalf("advanced width delta != 5")
	}

	// Cropped dense 10,000-value bus only paints visible window.
	denseWave := strings.Repeat("23456789", 1250)
	cropped, err := tgw.Render("@bounds 5000 5005\ndata: " + denseWave)
	if err != nil {
		t.Fatal(err)
	}
	if len(cropped) >= 12000 || strings.Count(cropped, "<path") >= 40 {
		t.Fatalf("cropped dense bus too large: %d B, %d paths", len(cropped), strings.Count(cropped, "<path"))
	}

	// Inline paint ID isolation and preserved literal text.
	docA, err := tgw.Render(`"url(#k0)": p...`)
	if err != nil {
		t.Fatal(err)
	}
	docB, err := tgw.Render("second: n...")
	if err != nil {
		t.Fatal(err)
	}
	assertWellFormedSVG(t, "inlineA", docA)
	assertWellFormedSVG(t, "inlineB", docB)
	if !strings.Contains(docA, ">url(#k0)<") {
		t.Fatalf("literal text corrupted")
	}

	// Special conversion round-trips from tests/native.rs.
	for _, src := range []string{
		"\"a:b; 🌊\": 23 => \"a # b\" \"line\\n\\u0001\\uD83C\\uDF0A\"\n",
		"@empty\n",
		"@tick 0\n@every -2\n: p...\n",
		"@tick 0.25 0.1\n@bounds 1 2\n@group outer\n  @group inner\n    a: 01\n  @end\n@end\n",
		"p: path M0,0 L1,1\n",
		": ; node=a...b\n@edge a<->b label\n",
	} {
		want, err := tgw.Render(src)
		if err != nil {
			t.Fatalf("Render(%q): %v", src, err)
		}
		conv, err := tgw.ToTGW(src)
		if err != nil {
			t.Fatalf("ToTGW(%q): %v", src, err)
		}
		got, err := tgw.Render(conv)
		if err != nil || got != want {
			t.Fatalf("round-trip mismatch for %q: err=%v", src, err)
		}
	}

	// Wave parse/path/tick/overflow invalid cases must error and clear *out.
	waveErrors := []string{
		"",
		"[",
		"clk p...",
		"clk: abc",
		"@end\nclk:p",
		"@group Missing\nclk:p",
		"@nope x\nclk:p",
		"clk:p;period=0",
		"clk: p ; period=-1",
		"clk: p ; period=1e20",
		"clk:p;phase=NaN",
		"clk: p ; phase=1e20",
		"clk: p ; phase=-1e20",
		"clk:p;phase=1;phase=2",
		"clk:p;typo=2",
		"@scale 1.5\nclk:p",
		"@bounds 2 1\nclk:p",
		"data: 2 => \"oops",
		"data: 2 => \"a\"b",
		"@wvf extra\n",
		"@wvf\n@wvf\n",
		"clk: p ; node=.a.\n@edge a~>z\n",
		"clk: p ; node=.a.b\n@edge a-bad-b\n",
		"@tick 0 1e308\na: p",
		"@tick 1e308 1e308\nclk: p...\n",
		"clk: p........... ; period=1e14\n",
		"clk: 010101010101 ; period=1e14\n",
		strings.Repeat("@group nested\n", 65) + "clk:p\n" + strings.Repeat("@end\n", 65),
		// Malformed SVG path cases from src/path.rs
		"a: path !\n",
		"a: path 0 0\n",
		"a: path ,0 0\n",
		"a: path M,0 0\n",
		"a: path M0 0 L,1 1\n",
		"a: path M0 0,\n",
		"a: path M0 0,,1 1\n",
		"a: path M0 0,L1 1\n",
		"a: path M?\n",
		"a: path M0\n",
		"a: path M0,0 !\n",
		"a: path M0 0 L1e 0\n",
		"a: path M0 0 Z 1 2\n",
		"a: path M0 0 A1 1 0 2 0 1 1\n",
		"a: path L1 1\n",
		"a: path M0 0 L1e999 0\n",
		"a: path M1e9 0 h1\n",
		"a: path M0 1e9 v1\n",
		"a: path M1e9 0 l1 0\n",
		"a: path M1e9 0 c1 0 0 1 0 2\n",
		"a: path M0 0 A1e-300 1 0 1 1 1 1\n",
		"a: path M0 0 A1e9 1e9 0 1 1 5e-324 0\n",
	}
	out := make([]byte, 0, 1024)
	for _, src := range waveErrors {
		out = append(out[:0], "stale"...)
		err := tgw.RenderInto(src, &out)
		if err == nil {
			t.Fatalf("expected error for %q", src)
		}
		if len(out) != 0 {
			t.Fatalf("expected empty out on error for %q, got %q", src, out)
		}
		var terr *tgw.Error
		if !errors.As(err, &terr) || terr.Offset < 0 || terr.Offset > len(src) {
			t.Fatalf("invalid error for %q: %v", src, err)
		}
	}
}

func TestASMHLSGTLBoundaryAndErrorCases(t *testing.T) {
	checkErrors := func(cases []struct{ src, needle string }) {
		t.Helper()
		for _, tc := range cases {
			_, err := tgw.Render(tc.src)
			if err == nil {
				t.Fatalf("expected error containing %q for %q", tc.needle, tc.src)
			}
			var terr *tgw.Error
			if !errors.As(err, &terr) {
				t.Fatalf("expected *tgw.Error for %q, got %T", tc.src, err)
			}
			if !strings.Contains(terr.Message, tc.needle) {
				t.Fatalf("%q: message %q does not contain %q", tc.src, terr.Message, tc.needle)
			}
			if terr.Offset < 0 || terr.Offset > len(tc.src) {
				t.Fatalf("%q: offset %d out of range [0,%d]", tc.src, terr.Offset, len(tc.src))
			}
		}
	}

	// ASM errors + caps (depth 32, states 256, lines 32).
	var asmDeep strings.Builder
	asmDeep.WriteString("@asm\ns:\n  ? a\n")
	pad := "    "
	for level := 0; level < 33; level++ {
		if level > 0 {
			asmDeep.WriteString(pad + "0 ? a\n")
			pad += "  "
		}
	}
	asmDeep.WriteString(pad + "0 s\n" + pad + "1 s\n")

	var asmMany strings.Builder
	asmMany.WriteString("@asm\n")
	for i := 0; i <= 256; i++ {
		fmt.Fprintf(&asmMany, "s%d:\n  > s0\n", i)
	}

	var asmLines strings.Builder
	asmLines.WriteString("@asm\ns:\n")
	for i := 0; i < 32; i++ {
		fmt.Fprintf(&asmLines, "  out%d\n", i)
	}
	asmLines.WriteString("  > s\n")

	checkErrors([]struct{ src, needle string }{
		{"@asm extra\n", "@asm takes no arguments"},
		{"@asm\n  s:\n", "beginning of the line"},
		{"@asm\n@end\n", "@end is not used"},
		{"@asm\n@nope\n", "unknown directive"},
		{"@asm\na:\n@title later\n", "directives belong before"},
		{"@asm\na:\n  out\n  > a\n  more\n", "Moore outputs come before"},
		{"@asm\na:\n  > b\n  > a\n", "one exit"},
		{"@asm\ngo on:\n", "must be quoted"},
		{"@asm\na:\n  ? q\n    0 a\n", "exits 0 and 1"},
		{"@asm\na:\n  ? q\n    0 a\n    1 a\n    0 a\n", "extra exit"},
		{"@asm\na:\n  > missing\nb:\n", "states are a, b"},
		{"@asm\na:\n  > a\na:\n", "duplicate state"},
		{asmDeep.String(), "32"},
		{asmMany.String(), "256"},
		{asmLines.String(), "32 lines"},
	})

	// HLS errors + caps (cycle 63 ok, wide 32, cycles 64, ops 256).
	if _, err := tgw.Render("@hls\n63:\n  + a b -> s\n"); err != nil {
		t.Fatalf("HLS cycle 63 should succeed: %v", err)
	}
	var hlsWide, hlsDeep, hlsMany strings.Builder
	hlsWide.WriteString("@hls\n0:\n")
	for i := 0; i < 33; i++ {
		fmt.Fprintf(&hlsWide, "  + a b -> s%d\n", i)
	}
	hlsDeep.WriteString("@hls\n")
	for c := 0; c <= 64; c++ {
		fmt.Fprintf(&hlsDeep, "%d:\n", c)
	}
	hlsMany.WriteString("@hls\n")
	for i := 0; i < 257; i++ {
		if i%8 == 0 {
			fmt.Fprintf(&hlsMany, "%d:\n", i/8)
		}
		fmt.Fprintf(&hlsMany, "  + a b -> s%d\n", i)
	}

	checkErrors([]struct{ src, needle string }{
		{"@hls extra\n", "@hls takes no arguments"},
		{"@hls\n  0:\n", "column 0"},
		{"@hls\n@end\n", "@end is not used"},
		{"@hls\n@nope\n", "unknown directive"},
		{"@hls\n0:\n  + a b -> s\n@title later\n", "directives belong before"},
		{"@hls\n0:\n  + a b -> s\n  + s c -> t\n", "not ready"},
		{"@hls\n0:\n  + a b -> s\n1:\n  + c d -> s\n", "duplicate result"},
		{"@hls\n0:\n  + a -> -> s\n", "unknown operand"},
		{"@hls\n0:\n  - a - -> s\n", "unknown operand"},
		{"@hls\n0:\n  % a b -> s\n", "operators are +, -, *, /"},
		{"@hls\n1:\n  + a b -> s\n0:\n  + c d -> t\n", "must increase"},
		{"@hls\n60:\n  / a b -> y !8\n", "64"},
		{"@hls\n1:\n  + a b -> s !4294967295\n", "64"},
		{hlsWide.String(), "32"},
		{hlsDeep.String(), "64"},
		{hlsMany.String(), "256"},
	})

	// GTL errors + caps (depth 64, gates 256).
	var gtlDeep, gtlMany strings.Builder
	gtlDeep.WriteString("@gtl\nand a b -> s0\n")
	for i := 1; i <= 64; i++ {
		fmt.Fprintf(&gtlDeep, "not s%d -> s%d\n", i-1, i)
	}
	gtlMany.WriteString("@gtl\n")
	for i := 0; i < 257; i++ {
		fmt.Fprintf(&gtlMany, "and a b -> s%d\n", i)
	}

	checkErrors([]struct{ src, needle string }{
		{"@gtl extra\n", "@gtl takes no arguments"},
		{"@gtl\n@end\n", "@end is not used"},
		{"@gtl\n@asm\n", "@asm is not used"},
		{"@gtl\n@hls\n", "@hls is not used"},
		{"@gtl\n@wvf\n", "@wvf is not used"},
		{"@gtl\n@nope\n", "unknown directive"},
		{"@gtl\nand a b -> y\n@title later\n", "directives belong before"},
		{"@gtl\nbuf a -> y\n", "unknown gate"},
		{"@gtl\nbuf a -> y\n", "and, or, not, nand, nor, xor, xnor, mux"},
		{"@gtl\nand a -> y\n", "takes 2 inputs"},
		{"@gtl\nnot a b -> y\n", "takes 1 input"},
		{"@gtl\nmux s a -> y\n", "takes 3 inputs"},
		{"@gtl\nnot a -> y z\n", "takes 1 output"},
		{"@gtl\nand a b -> y\nor c d -> y\n", "duplicate result"},
		{"@gtl\nand d a -> y\nnot b -> d\n", "not defined yet"},
		{"@gtl\nand a y -> y\n", "own output"},
		{"@gtl\nand b x -> a\nand a y -> b\n", "not defined yet"},
		{"@gtl\nand a b c d e f g h i -> y\n", "exceeds 8 inputs"},
		{"@gtl\nnot a -> b c d e f g h i j\n", "exceeds 8 outputs"},
		{gtlDeep.String(), "64"},
		{gtlMany.String(), "256"},
	})
}

func TestTextWidthUnicodeAndEdgeSizes(t *testing.T) {
	clock := tgw.TextWidth("clock", 12)
	if !(clock >= 27 && clock < 34) {
		t.Fatalf("TextWidth(clock, 12) = %v, want [27, 34)", clock)
	}
	if !(tgw.TextWidth("WWWW", 12) > 3*tgw.TextWidth("iiii", 12)) {
		t.Fatalf("Latin metrics not proportional")
	}
	if tgw.TextWidth("clock", 24) != clock*2 {
		t.Fatalf("TextWidth scaling mismatch")
	}
	if tgw.TextWidth("", 12) != 0 {
		t.Fatalf("empty string width != 0")
	}

	// Combining marks and ZWSP.
	if tgw.TextWidth("é", 12) != tgw.TextWidth("e\u0301", 12) {
		t.Fatalf("combining acute width mismatch")
	}
	if tgw.TextWidth("a", 12) != tgw.TextWidth("a\u0301\u0323", 12) {
		t.Fatalf("stacked combining marks width mismatch")
	}
	if tgw.TextWidth("ab", 12) != tgw.TextWidth("a\u200bb", 12) {
		t.Fatalf("ZWSP added phantom width")
	}
	if tgw.TextWidth("时钟", 12) < 24 {
		t.Fatalf("CJK width too narrow: %v", tgw.TextWidth("时钟", 12))
	}

	// Emoji grapheme clusters.
	woman := tgw.TextWidth("👩", 12)
	if tgw.TextWidth("👩‍💻", 12) != woman {
		t.Fatalf("ZWJ emoji sequence width mismatch")
	}
	if tgw.TextWidth("👩🏽", 12) != woman {
		t.Fatalf("skin-tone emoji width mismatch")
	}
	if tgw.TextWidth("🇨🇳", 12) != woman {
		t.Fatalf("flag emoji width mismatch")
	}
	if tgw.TextWidth("🇨🇳🇺🇸", 12) != 2*woman {
		t.Fatalf("two flags width mismatch")
	}
	if !(tgw.TextWidth("1️⃣", 12) > tgw.TextWidth("1", 12)) {
		t.Fatalf("keycap emoji width not wider than digit")
	}

	// Invalid sizes default to 12.0.
	for _, size := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1, 0} {
		if tgw.TextWidth("clock", size) != clock {
			t.Fatalf("invalid size %v did not default to 12.0", size)
		}
	}
}

func TestRetainedDiagramsShareLayoutConcurrentlyWithoutSharingPaletteOrOutput(t *testing.T) {
	custom := tgw.Light
	custom.Paper = "#223344"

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
			var custExpected []byte
			if err := diagram.RenderThemed(&custExpected, 2, &custom); err != nil {
				t.Fatalf("RenderThemed(custom): %v", err)
			}

			const workers = 8
			var wg sync.WaitGroup
			errsCh := make(chan error, workers*3)
			for i := 0; i < workers; i++ {
				wg.Add(3)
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
				go func() {
					defer wg.Done()
					out := []byte("stale")
					if err := diagram.RenderThemed(&out, 2, &custom); err != nil {
						errsCh <- err
						return
					}
					if !bytes.Equal(out, custExpected) {
						errsCh <- errors.New("concurrent custom indented render mismatch")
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

	// Parse & render errors with BOM across all 4 diagram types + delayed layout error.
	sources := []string{
		"@wvf\r\n波: p?\r\n",
		"@asm\nidle:\n  > missing\n",
		"@hls\n0:\n  + a b -> s\n  * s c -> y\n",
		"@gtl\nnot a b -> y\n",
		"@tick 1e308 1e308\nclk: p...\n",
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
		if bErr.Offset != len(withBOM) && !utf8.RuneStart(withBOM[bErr.Offset]) {
			t.Fatalf("BOM error offset %d is not a UTF-8 rune boundary in %q", bErr.Offset, withBOM)
		}
		if _, errPlainConv := tgw.ToTGW(src); errPlainConv != nil {
			_, errBOMConv := tgw.ToTGW(withBOM)
			var pcErr, bcErr *tgw.Error
			if !errors.As(errPlainConv, &pcErr) || !errors.As(errBOMConv, &bcErr) || bcErr.Offset != pcErr.Offset+3 {
				t.Fatalf("BOM ToTGW offset mismatch for %q: plain=%v bom=%v", src, errPlainConv, errBOMConv)
			}
		}
	}

	if tgw.Version != "1.1.0" {
		t.Fatalf("tgw.Version = %q, want %q", tgw.Version, "1.1.0")
	}
}

func TestDoubleBOMInvalidUTF8AndClonedWaveErr(t *testing.T) {
	// 1. Double UTF-8 BOM: at most one leading BOM is stripped.
	// For "\ufeff\ufeffclk: p\n", the second BOM stays part of the signal name.
	doubleBOMWave := "\ufeff\ufeffclk: p\n"
	singleBOMWave := "\ufeffclk: p\n"
	gotDouble, err := tgw.Render(doubleBOMWave)
	if err != nil {
		t.Fatalf("Render(doubleBOMWave): %v", err)
	}
	gotSingle, err := tgw.Render(singleBOMWave)
	if err != nil {
		t.Fatalf("Render(singleBOMWave): %v", err)
	}
	if gotDouble == gotSingle {
		t.Fatalf("double BOM wave was silently double-stripped (matched single BOM)")
	}
	if !strings.Contains(gotDouble, ">\ufeffclk<") {
		t.Fatalf("double BOM wave did not preserve second BOM in signal label")
	}

	// For "\ufeff\ufeff@asm\nidle:\n  > idle\n", stripping only one BOM leaves
	// "\ufeff@asm" so it must not dispatch to the ASM parser.
	doubleBOMAsm := "\ufeff\ufeff@asm\nidle:\n  > idle\n"
	if _, err := tgw.Parse(doubleBOMAsm); err == nil {
		t.Fatalf("expected error for double-BOM @asm input, got nil")
	} else {
		var terr *tgw.Error
		if !errors.As(err, &terr) || terr.Offset != 3 {
			t.Fatalf("double-BOM @asm error = %v, want *tgw.Error at offset 3", err)
		}
	}

	// If Rust reference binary is available, verify double-BOM parity directly.
	if refBin := findRustRefBin(); refBin != "" {
		refOut, refErr, refCode := runRustRef(t, refBin, []byte(doubleBOMWave))
		if refCode != 0 || len(refErr) != 0 {
			t.Fatalf("rust ref doubleBOMWave failed: code=%d err=%q", refCode, refErr)
		}
		if gotDouble+"\n" != string(refOut) {
			t.Fatalf("doubleBOMWave mismatch vs Rust (go=%dB rust=%dB)", len(gotDouble)+1, len(refOut))
		}
		_, _, asmRefCode := runRustRef(t, refBin, []byte(doubleBOMAsm))
		if asmRefCode == 0 {
			t.Fatalf("expected rust ref to reject doubleBOMAsm")
		}
	}

	// 2. Invalid UTF-8 rejected at library boundary with exact byte offset and cleared *out.
	invalidCases := []struct {
		name   string
		src    string
		offset int
	}{
		{"leading_invalid", "\xfe@gtl\nand a b -> y\n", 0},
		{"mid_invalid_sequence", "a\xc3\x28b: p\n", 1},
		{"trailing_invalid", "clk: p\n\xff", 7},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			checkErr := func(op string, err error) {
				t.Helper()
				if err == nil {
					t.Fatalf("%s: expected error for invalid UTF-8", op)
				}
				var terr *tgw.Error
				if !errors.As(err, &terr) {
					t.Fatalf("%s: expected *tgw.Error, got %T (%v)", op, err, err)
				}
				if terr.Offset != tc.offset {
					t.Fatalf("%s: offset = %d, want %d (msg=%q)", op, terr.Offset, tc.offset, terr.Message)
				}
			}
			_, err := tgw.Parse(tc.src)
			checkErr("Parse", err)
			_, err = tgw.Render(tc.src)
			checkErr("Render", err)
			_, err = tgw.ToTGW(tc.src)
			checkErr("ToTGW", err)

			out := []byte("stale output")
			checkErr("RenderInto", tgw.RenderInto(tc.src, &out))
			if len(out) != 0 {
				t.Fatalf("RenderInto did not clear *out on invalid UTF-8: %q", out)
			}
			out = []byte("stale output")
			checkErr("RenderOpts", tgw.RenderOpts(tc.src, &out, 2))
			if len(out) != 0 {
				t.Fatalf("RenderOpts did not clear *out on invalid UTF-8: %q", out)
			}
			out = []byte("stale output")
			checkErr("RenderThemed", tgw.RenderThemed(tc.src, &out, 0, &tgw.Dark))
			if len(out) != 0 {
				t.Fatalf("RenderThemed did not clear *out on invalid UTF-8: %q", out)
			}
		})
	}

	// 3. Cached wave layout error is cloned on each return so caller mutation cannot corrupt it.
	delayedSrc := "\ufeff@tick 1e308 1e308\nclk: p...\n"
	diagram, err := tgw.Parse(delayedSrc)
	if err != nil {
		t.Fatalf("Parse(delayedSrc): %v", err)
	}
	out := []byte("stale")
	err1 := diagram.RenderInto(&out)
	if err1 == nil || len(out) != 0 {
		t.Fatalf("first RenderInto: err=%v len(out)=%d", err1, len(out))
	}
	var terr1 *tgw.Error
	if !errors.As(err1, &terr1) || terr1.Offset != 3 {
		t.Fatalf("first error = %v, want *tgw.Error at offset 3", err1)
	}
	origMsg := terr1.Message
	terr1.Offset = 999
	terr1.Message = "mutated by caller"

	out = []byte("stale2")
	err2 := diagram.RenderInto(&out)
	if err2 == nil || len(out) != 0 {
		t.Fatalf("second RenderInto: err=%v len(out)=%d", err2, len(out))
	}
	var terr2 *tgw.Error
	if !errors.As(err2, &terr2) {
		t.Fatalf("second error = %T, want *tgw.Error", err2)
	}
	if terr2 == terr1 {
		t.Fatalf("cached waveErr returned same pointer without cloning")
	}
	if terr2.Offset != 3 || terr2.Message != origMsg {
		t.Fatalf("cached waveErr corrupted: got {%d, %q}, want {3, %q}", terr2.Offset, terr2.Message, origMsg)
	}
}

func TestMalformedInputsAreBounded(t *testing.T) {
	// Deterministic generators ported from tests/native.rs and tests/render.rs.
	{
		alphabet := []rune{':', ';', '=', '>', '#', '@', '[', ']', '\'', '"', '\\', ' ', '\n', 'p', '.', '0', '波'}
		var state uint64 = 92761
		for length := 0; length < 120; length++ {
			for rep := 0; rep < 8; rep++ {
				var sb strings.Builder
				sb.WriteString("@title fuzz\nclk:")
				for j := 0; j < length; j++ {
					state = state*6364136223846793005 + 1
					sb.WriteRune(alphabet[int((state>>32)%uint64(len(alphabet)))])
				}
				_, _ = tgw.Render(sb.String())
			}
		}
	}
	{
		alphabet := []rune{'{', '}', '[', ']', '"', '\\', '/', '*', ':', ',', '.', '+', '-', '0', '1', 'e', 'a', ' ', '\n', '波'}
		var seed uint64 = 0x317f9
		for length := 0; length < 160; length++ {
			for rep := 0; rep < 12; rep++ {
				var sb strings.Builder
				sb.WriteString("clk:")
				for j := 0; j < length; j++ {
					seed = seed*6364136223846793005 + 1
					sb.WriteRune(alphabet[int((seed>>32)%uint64(len(alphabet)))])
				}
				_, _ = tgw.Render(sb.String())
			}
		}
	}
}
