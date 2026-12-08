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

const (
	// Checked-in fixture snapshots live in tests/fixtures/*.svg and examples/transfer.svg.
	expectedWaveFixturesMin = 18
)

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
	root := repoRoot(t)

	type fixtureCase struct {
		name    string
		srcPath string
		svgPath string
	}

	var cases []fixtureCase
	cases = append(cases, fixtureCase{
		name:    "examples/transfer",
		srcPath: filepath.Join(root, "examples", "transfer.tgw"),
		svgPath: filepath.Join(root, "examples", "transfer.svg"),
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
			name:    "tests/fixtures/" + stem,
			srcPath: filepath.Join(fixturesDir, entry.Name()),
			svgPath: filepath.Join(fixturesDir, stem+".svg"),
		})
	}

	if len(cases) < expectedWaveFixturesMin {
		t.Fatalf("expected >= %d wave fixtures, got %d", expectedWaveFixturesMin, len(cases))
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcBytes, err := os.ReadFile(tc.srcPath)
			if err != nil {
				t.Fatalf("read source: %v", err)
			}
			source := string(srcBytes)

			// 1. Compact SVG parity against checked-in snapshot.
			gotSVG, werr := renderString(source, 0, &scheme.Light)
			if werr != nil {
				t.Fatalf("render compact: %v", werr)
			}
			wantSVG, err := os.ReadFile(tc.svgPath)
			if err != nil {
				t.Fatalf("read snapshot %s: %v", tc.svgPath, err)
			}
			wantSVG = bytes.TrimRight(wantSVG, "\r\n")
			if !bytes.Equal(gotSVG, wantSVG) {
				t.Fatalf("compact SVG mismatch:\ngot (%d bytes): %s\nwant (%d bytes): %s",
					len(gotSVG), gotSVG, len(wantSVG), wantSVG)
			}

			// 2. Indented SVG is well-formed and ends with '\n'.
			gotIndent2, werr := renderString(source, 2, &scheme.Light)
			if werr != nil {
				t.Fatalf("render indent2: %v", werr)
			}
			if !bytes.HasPrefix(gotIndent2, []byte("<svg ")) || !bytes.HasSuffix(gotIndent2, []byte("</svg>\n")) {
				t.Fatalf("indent2 SVG malformed")
			}

			// 3. Format idempotence & render-before/after-format identity.
			gotConv, werr := formatString(source)
			if werr != nil {
				t.Fatalf("format: %v", werr)
			}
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

			// 4. CRLF renders identically to LF.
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

func TestAuditRegressionCases(t *testing.T) {
	// 1. Unicode node label visibility matches Rust char::is_uppercase() (Lu | Other_Uppercase).
	for _, hidden := range []string{"A", "Z", "Ω", "Ä", "Д", "Ⅰ"} {
		if showNodeLabel(hidden) {
			t.Fatalf("showNodeLabel(%q) = true, want false (uppercase hidden)", hidden)
		}
		svg, err := renderString("sig: 01.. ; node=."+hidden+"..\n", 0, &scheme.Light)
		if err != nil {
			t.Fatalf("render uppercase node %q: %v", hidden, err)
		}
		if strings.Contains(string(svg), ">"+hidden+"</text>") {
			t.Fatalf("uppercase single-rune node %q should not draw a visible pill: %s", hidden, svg)
		}
	}
	for _, visible := range []string{"a", "z", "0", "ω", "ä", "д", "AB", "Ω1"} {
		if !showNodeLabel(visible) {
			t.Fatalf("showNodeLabel(%q) = false, want true", visible)
		}
		nodeSpec := "." + visible + ".."
		if len([]rune(visible)) > 1 {
			nodeSpec = ".[" + visible + "].."
		}
		svg, err := renderString("sig: 01.. ; node="+nodeSpec+"\n", 0, &scheme.Light)
		if err != nil {
			t.Fatalf("render visible node %q: %v", visible, err)
		}
		if !strings.Contains(string(svg), ">"+visible+"</text>") {
			t.Fatalf("visible node %q missing label pill: %s", visible, svg)
		}
	}

	// 2. tickFilter boundary at 2^63 (float64(math.MaxInt64)) and non-finite inputs.
	first, period, ok := tickFilter(-float64(math.MaxInt64), 1e20)
	if !ok || first < 0 || first != math.MaxInt64 || period != math.MaxInt64 {
		t.Fatalf("tickFilter(2^63 boundary) = (%d, %d, %v), want (MaxInt64, MaxInt64, true)", first, period, ok)
	}
	for _, bad := range []struct{ off, every float64 }{
		{math.NaN(), 1.0},
		{math.Inf(1), 1.0},
		{0.0, math.NaN()},
		{0.0, math.Inf(1)},
		{0.0, math.Inf(-1)},
	} {
		if f, p, ok := tickFilter(bad.off, bad.every); ok {
			t.Fatalf("tickFilter(%v, %v) = (%d, %d, true), want false", bad.off, bad.every, f, p)
		}
	}

	// 3. divCeil64 overflow safety and writeTicks with period == MaxInt64 and minimum >= 2.
	if got := divCeil64(2, math.MaxInt64); got != 1 {
		t.Fatalf("divCeil64(2, MaxInt64) = %d, want 1", got)
	}
	if got := divCeil64(math.MaxInt64, math.MaxInt64); got != 1 {
		t.Fatalf("divCeil64(MaxInt64, MaxInt64) = %d, want 1", got)
	}
	if got := divCeil64(math.MaxInt64, 10_000); got != 922337203685478 {
		t.Fatalf("divCeil64(MaxInt64, 10000) = %d, want 922337203685478", got)
	}
	tkWide := scan.Tick{Kind: scan.TickSeries, Offset: 0.0, Step: 1.0, DP: 15, Fixed: true}
	_ = writeTicks(nil, &tkWide, 0.0, 40.0, 0.0, 20, 1e25, &scheme.Light)

	// 4. checkedMul64 MinInt64 * -1 does not panic.
	if _, ok := checkedMul64(-1, math.MinInt64); ok {
		t.Fatalf("checkedMul64(-1, MinInt64) should fail")
	}
	if _, ok := checkedMul64(math.MinInt64, -1); ok {
		t.Fatalf("checkedMul64(MinInt64, -1) should fail")
	}

	// 5. tickPrecision saturating subtraction for extreme negative exponents.
	if got := tickPrecision("0.0e-9223372036854775808"); got != 15 {
		t.Fatalf("tickPrecision extreme negative exp = %d, want 15", got)
	}
	if got := tickPrecision("1.23e9223372036854775807"); got != 0 {
		t.Fatalf("tickPrecision extreme positive exp = %d, want 0", got)
	}

	// 6. pathExtent accepts subnormal underflow (1e-500 -> 0.0) matching Rust f64::from_str.
	if got, err := pathExtent("M0 0 L1e-500 0"); err != nil || got != 0.0 {
		t.Fatalf("pathExtent(1e-500) = (%v, %v), want (0, nil)", got, err)
	}
	if got, err := pathExtent("M0 0 L2.5 1e-500"); err != nil || got != 2.5 {
		t.Fatalf("pathExtent(2.5, 1e-500) = (%v, %v), want (2.5, nil)", got, err)
	}

	// 7. Rust-compatible debug escaping of control chars in parser errors.
	if _, err := Parse("clk: p\x00\n"); err == nil || !strings.Contains(err.Message, `'\0'`) {
		t.Fatalf("expected '\\0' in error, got %v", err)
	}
	if _, err := Parse("clk: p\x07\n"); err == nil || !strings.Contains(err.Message, `'\u{7}'`) {
		t.Fatalf("expected '\\u{7}' in error, got %v", err)
	}
	if _, err := Parse("clk: p ; \x07=1\n"); err == nil || !strings.Contains(err.Message, `"\u{7}"`) {
		t.Fatalf("expected \"\\u{7}\" in error, got %v", err)
	}

	// 8. Error precedence: wave compile overflow reported before invalid node syntax.
	doc, err := Parse("clk: p........... ; period=1e14 ; node=.[unclosed\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, lerr := ComputeLayout(doc); lerr == nil || !strings.Contains(lerr.Message, "wave is too long") {
		t.Fatalf("expected 'wave is too long' before node error, got %v", lerr)
	}

	// 9. Fast pre-skip / post-skip in compileWindowInto matches unoptimized compilation
	// across dot continuations after 8 digits, gaps, subcycles, and fractional phase.
	trickyWaves := []struct {
		wave  string
		phase float64
		width float64
	}{
		{"23456789....23456789", 10.0, 6.0},
		{"23456789|...23456789", 10.0, 6.0},
		{"2345678923456789<2345>2345678923456789", 12.0, 8.0},
		{strings.Repeat("23456789", 50), 100.0, 10.0},
		{strings.Repeat("23456789", 50) + "........" + strings.Repeat("23456789", 50), 100.5, 10.0},
	}
	for _, tc := range trickyWaves {
		var fast, ref waveOut
		if _, _, err := compileWindowInto(&fast, tc.wave, 1.0, 1, tc.phase, tc.width, false, nil); err != nil {
			t.Fatalf("fast compile %q: %v", tc.wave, err)
		}
		// trackMarkers=true disables fast-skip, serving as direct reference.
		if _, _, err := compileWindowInto(&ref, tc.wave, 1.0, 1, tc.phase, tc.width, true, nil); err != nil {
			t.Fatalf("ref compile %q: %v", tc.wave, err)
		}
		if fast.length != ref.length || fast.skip != ref.skip || len(fast.pats) != len(ref.pats) {
			t.Fatalf("fast-skip mismatch on %q: fast=(len=%d pats=%d) ref=(len=%d pats=%d)",
				tc.wave, fast.length, len(fast.pats), ref.length, len(ref.pats))
		}
		for i := range ref.pats {
			if fast.pats[i] != ref.pats[i] {
				t.Fatalf("fast-skip pat[%d] mismatch on %q: got=%+v want=%+v", i, tc.wave, fast.pats[i], ref.pats[i])
			}
		}
	}

	// 10. Reused small buffer grows cleanly and produces exact output.
	bus1kSrc := "bus: " + strings.Repeat("23456789", 125)
	docBus, err := Parse(bus1kSrc)
	if err != nil {
		t.Fatal(err)
	}
	layBus, err := ComputeLayout(docBus)
	if err != nil {
		t.Fatal(err)
	}
	expectedBus, err := WriteThemed(docBus, layBus, nil, 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	smallBuf := make([]byte, 0, 16)
	gotBus, err := WriteThemed(docBus, layBus, smallBuf, 0, &scheme.Light)
	if err != nil || !bytes.Equal(gotBus, expectedBus) {
		t.Fatalf("small reused buffer mismatch: err=%v len=%d want=%d", err, len(gotBus), len(expectedBus))
	}

	// 11. drawGapString ASCII and Unicode case parity.
	gapSVG, err := renderString("@gaps . | 1 2 3 [ ] ( ) a A ω Ω\nclk: p...........\n", 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gapSVG), `translate(60)`) || !strings.Contains(string(gapSVG), `translate(400)`) {
		t.Fatalf("unexpected gap positions: %s", gapSVG)
	}

	// 12. Retained WriteThemed makes 0 heap allocations with warmed destination buffer.
	for _, wl := range waveBenchWorkloads() {
		d, perr := Parse(wl.source)
		if perr != nil {
			t.Fatalf("%s parse: %v", wl.name, perr)
		}
		l, lerr := ComputeLayout(d)
		if lerr != nil {
			t.Fatalf("%s layout: %v", wl.name, lerr)
		}
		warm, werr := WriteThemed(d, l, nil, 0, &scheme.Light)
		if werr != nil {
			t.Fatalf("%s warm: %v", wl.name, werr)
		}
		buf := make([]byte, 0, max(len(warm), l.estTotal))
		allocs := testing.AllocsPerRun(50, func() {
			var rerr *errs.Error
			buf, rerr = WriteThemed(d, l, buf, 0, &scheme.Light)
			if rerr != nil {
				t.Fatalf("%s render: %v", wl.name, rerr)
			}
		})
		if allocs != 0 {
			t.Fatalf("%s retained WriteThemed allocs = %v, want 0", wl.name, allocs)
		}
	}
}
