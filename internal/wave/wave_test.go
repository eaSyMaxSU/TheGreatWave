package wave

import (
	"bytes"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/scan"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

const refOutRoot = `C:\Users\maxsu\.gemini\antigravity-cli\brain\a4d5046f-e9d5-451d-9f62-ddab1d328ee2\scratch\ref_out`

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func renderString(source string, indent uint8, s *scheme.Scheme) ([]byte, *errs.Error) {
	norm, base := scan.StripBOM(source)
	doc, err := Parse(norm)
	if err != nil {
		err.Offset += base
		return nil, err
	}
	layout, err := ComputeLayout(doc)
	if err != nil {
		err.Offset += base
		return nil, err
	}
	out, err := WriteThemed(doc, layout, nil, indent, s)
	if err != nil {
		err.Offset += base
		return nil, err
	}
	return out, nil
}

func formatString(source string) (string, *errs.Error) {
	doc, err := Parse(source)
	if err != nil {
		return "", err
	}
	return Format(doc), nil
}

func TestReferenceOutputParity(t *testing.T) {
	if _, err := os.Stat(refOutRoot); err != nil {
		t.Skipf("reference output directory %s not accessible: %v", refOutRoot, err)
	}
	root := repoRoot(t)

	type fixtureCase struct {
		name      string
		srcPath   string
		refPrefix string
	}

	var cases []fixtureCase
	cases = append(cases, fixtureCase{
		name:      "examples/transfer",
		srcPath:   filepath.Join(root, "examples", "transfer.tgw"),
		refPrefix: filepath.Join(refOutRoot, "examples", "transfer"),
	})

	fixturesDir := filepath.Join(root, "tests", "fixtures")
	entries, err := os.ReadDir(fixturesDir)
	if err != nil {
		t.Fatalf("readdir %s: %v", fixturesDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tgw") {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), ".tgw")
		if stem == "asm" || stem == "hls" || stem == "gtl" {
			continue
		}
		cases = append(cases, fixtureCase{
			name:      "tests/fixtures/" + stem,
			srcPath:   filepath.Join(fixturesDir, entry.Name()),
			refPrefix: filepath.Join(refOutRoot, "tests", "fixtures", stem),
		})
	}

	if len(cases) < 18 {
		t.Fatalf("expected >= 18 wave fixtures, got %d", len(cases))
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcBytes, err := os.ReadFile(tc.srcPath)
			if err != nil {
				t.Fatalf("read source: %v", err)
			}
			source := string(srcBytes)

			// 1. Compact SVG parity (CLI appends trailing '\n' to compact SVG).
			gotSVG, werr := renderString(source, 0, &scheme.Light)
			if werr != nil {
				t.Fatalf("render compact: %v", werr)
			}
			wantSVG, err := os.ReadFile(tc.refPrefix + ".svg")
			if err != nil {
				t.Fatalf("read ref svg: %v", err)
			}
			wantSVG = bytes.TrimSuffix(wantSVG, []byte("\n"))
			if !bytes.Equal(gotSVG, wantSVG) {
				t.Fatalf("compact SVG mismatch:\ngot (%d bytes): %s\nwant (%d bytes): %s",
					len(gotSVG), gotSVG, len(wantSVG), wantSVG)
			}

			// 2. Indented SVG parity (indent=2 already ends with '\n').
			gotIndent2, werr := renderString(source, 2, &scheme.Light)
			if werr != nil {
				t.Fatalf("render indent2: %v", werr)
			}
			wantIndent2, err := os.ReadFile(tc.refPrefix + ".indent2.svg")
			if err != nil {
				t.Fatalf("read ref indent2: %v", err)
			}
			if !bytes.Equal(gotIndent2, wantIndent2) {
				t.Fatalf("indent2 SVG mismatch:\ngot (%d bytes)\nwant (%d bytes)",
					len(gotIndent2), len(wantIndent2))
			}

			// 3. Canonical .convert.tgw parity.
			gotConv, werr := formatString(source)
			if werr != nil {
				t.Fatalf("format: %v", werr)
			}
			wantConv, err := os.ReadFile(tc.refPrefix + ".convert.tgw")
			if err != nil {
				t.Fatalf("read ref convert.tgw: %v", err)
			}
			if gotConv != string(wantConv) {
				t.Fatalf("convert.tgw mismatch:\ngot:\n%s\nwant:\n%s", gotConv, string(wantConv))
			}

			// 4. Format idempotence & render-before/after-format identity.
			gotConv2, werr := formatString(gotConv)
			if werr != nil {
				t.Fatalf("format twice: %v", werr)
			}
			if gotConv2 != gotConv {
				t.Fatalf("format not idempotent:\nfirst:\n%s\nsecond:\n%s", gotConv, gotConv2)
			}
			afterSVG, werr := renderString(gotConv, 0, &scheme.Light)
			if werr != nil {
				t.Fatalf("render after format: %v", werr)
			}
			if !bytes.Equal(afterSVG, gotSVG) {
				t.Fatalf("render changed after format")
			}

			// 5. CRLF renders identically to LF.
			crlf := strings.ReplaceAll(source, "\n", "\r\n")
			crlfSVG, werr := renderString(crlf, 0, &scheme.Light)
			if werr != nil {
				t.Fatalf("render CRLF: %v", werr)
			}
			if !bytes.Equal(crlfSVG, gotSVG) {
				t.Fatalf("CRLF render mismatch")
			}
		})
	}
}

func TestSchemesAndConcurrentRetainedLayout(t *testing.T) {
	const sample = "@title Palette\n@footer Foot\n@tick 0\n@grid on\n" +
		"@group Inner\n  clk: p.....\n  data: =23456789\n  unknown: xx..\n" +
		"  bars: 0101 ; over=123456789 under=1.2.3.4.5.6.7.8.9\n" +
		"  analog: path M0,0 L2,1\n  gap: 01|10\n@end\n" +
		"a: 01.. ; node=.a.\nb: 0.1. ; node=..b\n@edge a~>b delay\n@gaps | [\n"

	doc, err := Parse(sample)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	layout, err := ComputeLayout(doc)
	if err != nil {
		t.Fatalf("layout: %v", err)
	}

	// Render dark first to ensure layout is palette-independent.
	dark, err := WriteThemed(doc, layout, nil, 0, &scheme.Dark)
	if err != nil {
		t.Fatalf("dark: %v", err)
	}
	darkStr := string(dark)
	if !strings.Contains(darkStr, `fill="#10151f"`) || !strings.Contains(darkStr, `fill="#4b5d73"`) {
		t.Fatalf("dark scheme missing expected tokens: %s", darkStr)
	}
	if strings.Contains(darkStr, "#fff") || strings.Contains(darkStr, "#0041c4") {
		t.Fatalf("dark scheme leaked light tokens: %s", darkStr)
	}

	light, err := WriteThemed(doc, layout, nil, 0, &scheme.Light)
	if err != nil {
		t.Fatalf("light: %v", err)
	}
	if bytes.Equal(light, dark) {
		t.Fatalf("light and dark should differ")
	}

	custom := scheme.Light
	custom.Paper = "#fafafa"
	custom.Ink = "#111111"
	custom.Bracket = "#cc0000"
	customOut, err := WriteThemed(doc, layout, nil, 0, &custom)
	if err != nil {
		t.Fatalf("custom: %v", err)
	}
	if !strings.Contains(string(customOut), `fill="#fafafa"`) ||
		!strings.Contains(string(customOut), `stroke="#111111"`) ||
		!strings.Contains(string(customOut), `stroke:#cc0000`) {
		t.Fatalf("custom scheme missing tokens: %s", customOut)
	}

	// Concurrent renders with separate output buffers.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			buf := []byte("stale data")
			if i%2 == 0 {
				got, werr := WriteThemed(doc, layout, buf, 0, &scheme.Light)
				if werr != nil || !bytes.Equal(got, light) {
					t.Errorf("concurrent light mismatch: err=%v", werr)
				}
			} else {
				got, werr := WriteThemed(doc, layout, buf, 0, &scheme.Dark)
				if werr != nil || !bytes.Equal(got, dark) {
					t.Errorf("concurrent dark mismatch: err=%v", werr)
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestBufferReuseAndErrorClearing(t *testing.T) {
	// Buffer reuse resets out[:0] cleanly.
	doc, err := Parse("a: p...\n")
	if err != nil {
		t.Fatal(err)
	}
	layout, err := ComputeLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	first, err := WriteThemed(doc, layout, nil, 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	buf := append([]byte(nil), first...)
	buf = append(buf, "junk"...)
	second, err := WriteThemed(doc, layout, buf, 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(second, first) {
		t.Fatalf("buffer reuse mismatch")
	}

	// WriteThemed errors clear out to empty slice.
	badDoc, err := Parse("clk: p ; node=.a.\n@edge a~>z\n")
	if err != nil {
		t.Fatal(err)
	}
	badLayout, err := ComputeLayout(badDoc)
	if err != nil {
		t.Fatal(err)
	}
	out := []byte("old output")
	got, err := WriteThemed(badDoc, badLayout, out, 0, &scheme.Light)
	if err == nil {
		t.Fatalf("expected missing node error")
	}
	if len(got) != 0 {
		t.Fatalf("expected empty slice on error, got %q", got)
	}
	if !strings.Contains(err.Message, "z") || !strings.Contains(err.Message, "nodes are a") {
		t.Fatalf("unexpected error: %v", err)
	}

	// Layout error with BOM preserves offset=3.
	bomSrc := "\ufeff@tick 1e308 1e308\nclk: p...\n"
	_, lerr := renderString(bomSrc, 0, &scheme.Light)
	if lerr == nil || lerr.Offset != 3 {
		t.Fatalf("expected layout error at offset 3, got %v", lerr)
	}
}

func TestParserErrorsAndBOM(t *testing.T) {
	badInputs := []string{
		"",
		"clk p...",
		"clk: abc",
		"@end\nclk:p",
		"@group Missing\nclk:p",
		"@nope x\nclk:p",
		"clk:p;period=0",
		"clk:p;period=-1",
		"clk:p;phase=NaN",
		"clk:p;phase=1;phase=2",
		"clk:p;typo=2",
		"@scale 1.5\nclk:p",
		"@bounds 2 1\nclk:p",
		"data: 2 => \"oops",
		"data: 2 => \"a\"b",
		"@wvf extra\n",
		"@wvf\n@wvf\n",
		"// AXI read\nclk: p\n",
		"clk: p ; node=.[setup\n",
		"a: path M0 0 !\n",
		"@tick 0 1e308\na: p\n",
		"@group\n",
	}
	for _, in := range badInputs {
		if _, err := renderString(in, 0, &scheme.Light); err == nil {
			t.Fatalf("expected error for %q", in)
		}
	}

	// Exact byte offsets.
	for _, tc := range []struct {
		src    string
		needle string
	}{
		{"clk: p?\n", "?"},
		{"clk: p...\ndata: x.?.\n", "?"},
		{"clk: p ; period=0\n", "0"},
		{"clk: p ; typo=2\n", "typo"},
	} {
		_, err := Parse(tc.src)
		if err == nil {
			t.Fatalf("expected error for %q", tc.src)
		}
		want := strings.Index(tc.src, tc.needle)
		if err.Offset != want {
			t.Fatalf("%q: offset=%d want=%d (%s)", tc.src, err.Offset, want, err.Message)
		}
	}

	// BOM offset adjustment on CRLF multibyte source.
	crlfSrc := "@wvf\r\n波: p?\r\n"
	_, plainErr := Parse(crlfSrc)
	_, bomErr := Parse("\ufeff" + crlfSrc)
	if plainErr == nil || bomErr == nil {
		t.Fatalf("expected parse error")
	}
	if bomErr.Offset != plainErr.Offset+3 || bomErr.Message != plainErr.Message {
		t.Fatalf("BOM offset mismatch: plain=%+v bom=%+v", plainErr, bomErr)
	}

	// Nesting > 64 levels.
	deep := strings.Repeat("@group nested\n", 65) + "clk:p\n" + strings.Repeat("@end\n", 65)
	if _, err := Parse(deep); err == nil {
		t.Fatalf("expected group nesting error")
	}

	// Named multi-char node and edge round-trip.
	named := "clk: p..... ; node=..[setup]..[hold]\nrequest: 0.1..0 ; node=.[req]....\n@edge setup~>hold \"tSU\"\n@edge req->setup\n"
	svg, err := renderString(named, 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{">setup<", ">hold<", ">tSU<", ">req<", `width="340"`} {
		if !strings.Contains(string(svg), sub) {
			t.Fatalf("missing %q in %s", sub, svg)
		}
	}
	again, err := formatString(named)
	if err != nil {
		t.Fatal(err)
	}
	svgAgain, err := renderString(again, 0, &scheme.Light)
	if err != nil || !bytes.Equal(svgAgain, svg) {
		t.Fatalf("named node format round-trip mismatch")
	}
}

func TestNodePositionsOptimization(t *testing.T) {
	// 1. Compare selectedNodePositions against full nodePositions across complex waves.
	cases := []struct {
		wave   string
		period float64
		hscale int32
		node   string
	}{
		{"p.|", 1.25, 1, "..a"},
		{"0<1|>0|", 1.0, 1, "a.b.c"},
		{"0.1", 1.25, 1, ".a."},
		{"0.1....0....", 1.0, 2, "..a....b...."},
		{"<01>234<56>", 1.5, 1, "..[n1]...[n2].."},
		{"p...", 1.0, 1, "........Z"}, // beyond wave
	}
	for _, tc := range cases {
		slots, serr := scan.NodeSlots(tc.node)
		if serr != nil {
			t.Fatalf("NodeSlots(%q): %v", tc.node, serr)
		}
		full, err := nodePositions(tc.wave, tc.period, tc.hscale)
		if err != nil {
			t.Fatalf("nodePositions(%q): %v", tc.wave, err)
		}
		sel, symCount, err := selectedNodePositions(tc.wave, tc.period, tc.hscale, slots)
		if err != nil {
			t.Fatalf("selectedNodePositions(%q): %v", tc.wave, err)
		}
		if symCount != len(full) {
			t.Fatalf("%q: symCount=%d want=%d", tc.wave, symCount, len(full))
		}
		selIdx := 0
		for i, sl := range slots {
			if sl.Skip || i >= len(full) {
				continue
			}
			if selIdx >= len(sel) || sel[selIdx].slotIdx != i || sel[selIdx].origin != full[i] {
				t.Fatalf("%q slot %d: got %+v want %v", tc.wave, i, sel, full[i])
			}
			selIdx++
		}
		if selIdx != len(sel) {
			t.Fatalf("%q: unused sel entries: %d vs %d", tc.wave, selIdx, len(sel))
		}
	}

	// 2. 100k cycle 'p' clock with and without '; node=A' must produce byte-identical SVG.
	clock100k := "p" + strings.Repeat(".", 99_999)
	plainSVG, err := renderString("clk: "+clock100k, 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	nodeSVG, err := renderString("clk: "+clock100k+" ; node=A", 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plainSVG, nodeSVG) {
		t.Fatalf("100k clock with ; node=A differs from plain:\nplain (%d): %s\nnode (%d): %s",
			len(plainSVG), plainSVG, len(nodeSVG), nodeSVG)
	}

	// 3. Verify visible lowercase node, node beyond wave, fractional phase, and edge crossing crop.
	edgeCases := []string{
		// Visible lowercase node with fractional phase
		"sig: 01.0 ; phase=0.25 ; node=..a.\n",
		// Node beyond the wave extends canvas width
		"sig: p ; node=....A\n",
		// Edge crossing crop window (@bounds 2 6) where one endpoint is before crop and one after
		"@bounds 2 6\na: 01...... ; node=.A.....B\n@edge A->B cross\n",
		// Node inside crop with fractional phase and multi-char label
		"@bounds 1 5\na: 012345 ; phase=0.125 ; node=.a.[mid]..Z\n@edge a~>mid t\n",
	}
	for _, src := range edgeCases {
		svg, err := renderString(src, 0, &scheme.Light)
		if err != nil {
			t.Fatalf("edgeCase %q failed: %v", src, err)
		}
		if !strings.HasPrefix(string(svg), "<svg ") || !strings.HasSuffix(string(svg), "</svg>") {
			t.Fatalf("malformed SVG for %q", src)
		}
	}
	// Specifically check lowercase visible node pill and beyond-wave width expansion:
	lowerSVG, _ := renderString("sig: 01.0 ; phase=0.25 ; node=..a.\n", 0, &scheme.Light)
	if !strings.Contains(string(lowerSVG), ">a</text>") {
		t.Fatalf("missing lowercase node pill: %s", lowerSVG)
	}
	baseSVG, _ := renderString("sig: p\n", 0, &scheme.Light)
	beyondSVG, _ := renderString("sig: p ; node=....A\n", 0, &scheme.Light)
	if len(beyondSVG) == 0 || strings.Contains(string(beyondSVG), `width="80"`) || bytes.Equal(baseSVG, beyondSVG) {
		t.Fatalf("node beyond wave should extend canvas: %s", beyondSVG)
	}
	cropEdgeSVG, _ := renderString("@bounds 2 6\na: 01...... ; node=.A.....B\n@edge A->B cross\n", 0, &scheme.Light)
	if !strings.Contains(string(cropEdgeSVG), ">cross</text>") {
		t.Fatalf("edge crossing crop should still draw: %s", cropEdgeSVG)
	}
}

func TestPathExtentsAndValidation(t *testing.T) {
	if got, err := pathExtent("M0,0 L1e1,.5 h2 v-.5 l-1 0 Z"); err != nil || got != 12.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("m1 0 2 1"); err != nil || got != 3.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("M0 0 C4 0 4 1 0 1"); err != nil || got != 3.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("M0 0 Q4 0 0 1"); err != nil || got != 2.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("M.6.5L1-1 2-2"); err != nil || got != 2.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("M0 0 A1 1 0 011 1"); err != nil || got != 1.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("M0 0H1,2,3zM4 0h1"); err != nil || got != 5.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent(" \n\t"); err != nil || got != 0.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("M0 0 Q-4 0 0 1 T0 2"); err != nil || got != 2.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("M0 0 Q-4 0 0 1 L0 1 T0 2"); err != nil || got != 0.0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := pathExtent("M0 0 C-4 0 -4 1 0 1 S4 2 0 2"); err != nil || got != 3.0 {
		t.Fatalf("got %v, %v", got, err)
	}

	for _, tc := range []struct {
		p    string
		want float64
	}{
		{"M0 -1 A1 1 0 0 1 0 1", 1.0},
		{"M0 -1 A1 1 0 0 0 0 1", 0.0},
		{"M0 0 A1 1 0 1 1 1 1", 2.0},
		{"M0 0 A1 1 0 0 1 1 1", 1.0},
		{"M0 -1 A.1 .1 0 0 1 0 1", 1.0},
		{"M0 -1 A5e-324 5e-324 0 0 1 0 1", 1.0},
		{"M0 0 A1 1 0 1 1 1e-300 0", 1.0},
		{"M0 0 A0 1 0 1 1 1 1", 1.0},
		{"M0 0 A1 1 0 1 1 0 0", 0.0},
		{"M2.1213203435596424 2.1213203435596424 A3 1 45 0 0 -2.1213203435596424 -2.1213203435596424", math.Sqrt(5.0)},
	} {
		got, err := pathExtent(tc.p)
		if err != nil || math.Abs(got-tc.want) >= 1e-7 {
			t.Fatalf("%s: got=%v err=%v want=%v", tc.p, got, err, tc.want)
		}
	}

	for _, bad := range []string{
		"!", "0 0", ",0 0", "M,0 0", "M0 0 L,1 1", "M0 0,", "M0 0,,1 1",
		"M0 0,L1 1", "M?", "M0", "M0,0 !", "M0 0 L1e 0", "M0 0 Z 1 2",
		"M0 0 A1 1 0 2 0 1 1", "L1 1", "M0 0 L1e999 0",
		"M1e9 0 h1", "M0 1e9 v1", "M1e9 0 l1 0", "M1e9 0 c1 0 0 1 0 2",
		"M0 0 A1e-300 1 0 1 1 1 1", "M0 0 A1e9 1e9 0 1 1 5e-324 0",
	} {
		if _, err := pathExtent(bad); err == nil {
			t.Fatalf("expected path error for %q", bad)
		}
	}
}

func Test128BitTickArithmeticAndThinning(t *testing.T) {
	// 1. Direct small reference parity for fractional tick filters.
	for _, every := range []float64{0.1, 0.2, 0.3, 0.5, 0.75, 1.5, 2.5, 3.2, 10.0} {
		for _, offset := range []float64{0.0, 0.1, 0.25, 0.5, 1.0, 2.0, -1.0, -0.5} {
			var expected []int64
			for i := int64(0); i < 100; i++ {
				if modZero(float64(i)+offset, every) {
					expected = append(expected, i)
				}
			}
			first, period, ok := tickFilter(offset, every)
			var got []int64
			if ok {
				for i := first; i < 100; i += period {
					got = append(got, i)
				}
			}
			if len(got) != len(expected) {
				t.Fatalf("offset=%v every=%v: got=%v want=%v", offset, every, got, expected)
			}
			for k := range got {
				if got[k] != expected[k] {
					t.Fatalf("offset=%v every=%v: got=%v want=%v", offset, every, got, expected)
				}
			}
		}
	}

	// 2. 128-bit rational convergent edge cases (> 64-bit p).
	// A value whose continued fraction produces p > 2^64 while q <= 10^9:
	p, q, ok := rationalInterval(1e25 + 0.5)
	if !ok {
		t.Fatalf("expected 128-bit rationalInterval to succeed for 1e25+0.5")
	}
	if p.Cmp(new(big.Int).SetUint64(math.MaxUint64)) <= 0 {
		t.Fatalf("expected p > uint64::MAX, got p=%s q=%s", p.String(), q.String())
	}
	// Value exceeding 1e30 bound must fail cleanly without panicking.
	if _, _, ok := rationalInterval(1e31 + 0.5); ok {
		t.Fatalf("expected >1e30 rationalInterval to fail")
	}
	// Verify tickFilter does not panic or truncate on huge fractional every (> 2^64).
	_, period, ok := tickFilter(0.0, 1e25+0.5)
	if !ok || period != math.MaxInt64 {
		t.Fatalf("expected period=MaxInt64 for >2^64 p, got ok=%v period=%d", ok, period)
	}

	// 3. Thinning preserves phase.
	tk := scan.Tick{Kind: scan.TickSeries, Offset: 10001.0, Step: 1.0}
	out := writeTicks(nil, &tk, 0.0, 40.0, 0.0, 20, 2.0, &scheme.Light)
	svg := string(out)
	if !strings.Contains(svg, `x="40" y="0">10002</text>`) || strings.Contains(svg, `>10001</text>`) {
		t.Fatalf("phase broken: %s", svg)
	}

	// 4. Huge tick axis bounded to <= 10,000 labels.
	tkHuge := scan.Tick{Kind: scan.TickSeries, Offset: 1.0, Step: 1.0}
	hugeOut := writeTicks(nil, &tkHuge, 0.0, 40.0, 0.0, 1_000_000_000, 2.0, &scheme.Light)
	cnt := strings.Count(string(hugeOut), "<text ")
	if cnt <= 0 || cnt > 10_000 {
		t.Fatalf("huge tick count=%d", cnt)
	}

	// 5. Timing overflow bounds.
	for _, period := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1.0, 1e20} {
		if _, err := compileWindow("p", period, 1, 0.0, tooBig*4.0); err == nil {
			t.Fatalf("expected error for period=%v", period)
		}
	}
	for _, phase := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e20, -1e20} {
		if _, err := compileWindow("p", 1.0, 1, phase, tooBig*4.0); err == nil {
			t.Fatalf("expected error for phase=%v", phase)
		}
	}
	if _, err := compileWindow("p", 1.0, 0, 0.0, tooBig*4.0); err == nil {
		t.Fatalf("expected error for hscale=0")
	}
	if _, err := compileWindow("p...........", 1e14, 1, 0.0, tooBig*4.0); err == nil {
		t.Fatalf("expected overflow error")
	}
}
