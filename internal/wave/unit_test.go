package wave

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

func codeNameForTest(c code) string {
	suf := func(b byte) string {
		if b == '=' || b == '2' {
			return "-2"
		}
		if b >= '3' && b <= '9' {
			return "-" + string(b)
		}
		return ""
	}
	y1 := func(b byte) string {
		switch b {
		case 'p', 'P', 'l', 'L', '0':
			return "0"
		case 'n', 'N', 'h', 'H', '1':
			return "1"
		case 'x':
			return "x"
		case 'd':
			return "d"
		case 'u':
			return "u"
		case 'z':
			return "z"
		default:
			if b == '=' || (b >= '2' && b <= '9') {
				return "v"
			}
			return "x"
		}
	}
	x2 := func(b byte) string {
		switch b {
		case '0':
			return "0"
		case '1':
			return "1"
		case 'x':
			return "x"
		case 'd':
			return "d"
		case 'u':
			return "u"
		case 'z':
			return "z"
		default:
			if b == '=' || (b >= '2' && b <= '9') {
				return "v"
			}
			return "x"
		}
	}
	switch c.kind {
	case codeRise:
		return "pclk"
	case codeFall:
		return "nclk"
	case codeRiseA:
		return "Pclk"
	case codeFallA:
		return "Nclk"
	case codeLow:
		return "000"
	case codeHigh:
		return "111"
	case codeMid:
		return "zzz"
	case codeDashL:
		return "ddd"
	case codeDashH:
		return "uuu"
	case codeX:
		return "xxx"
	case codeBus:
		return "vvv-" + string('0'+c.a)
	case codeSoft:
		return y1(c.a) + "m" + x2(c.b) + suf(c.a) + suf(c.b)
	default:
		return ""
	}
}

func visibleNamesForTest(w *waveOut) []string {
	skip := max(w.skip, 0)
	var all []string
	for _, p := range w.pats {
		switch p.kind {
		case patFill:
			lo := max(p.at, skip)
			hi := p.at + p.extra
			if lo < hi {
				n := codeNameForTest(p.s0)
				for i := lo; i < hi; i++ {
					all = append(all, n)
				}
			}
		case patLead:
			if p.at >= skip {
				all = append(all, codeNameForTest(p.s0))
			}
			lo := max(p.at+1, skip)
			hi := p.at + 1 + p.extra
			if lo < hi {
				n := codeNameForTest(p.s1)
				for i := lo; i < hi; i++ {
					all = append(all, n)
				}
			}
		case patClock:
			cur := p.at
			for t := int64(0); t < p.times; t++ {
				if cur >= skip {
					all = append(all, codeNameForTest(p.s0))
				}
				cur++
				for e := int64(0); e < p.extra; e++ {
					if cur >= skip {
						all = append(all, codeNameForTest(p.s1))
					}
					cur++
				}
				if cur >= skip {
					all = append(all, codeNameForTest(p.s2))
				}
				cur++
				for e := int64(0); e < p.extra; e++ {
					if cur >= skip {
						all = append(all, codeNameForTest(p.s3))
					}
					cur++
				}
			}
		}
	}
	return all
}

func TestWaveBricksAndMarkers(t *testing.T) {
	check := func(wave string, period float64, hscale int32, phase float64, want []string) {
		t.Helper()
		w, err := compileWindow(wave, period, hscale, phase*2.0, tooBig*4.0)
		if err != nil {
			t.Fatalf("%s: %v", wave, err)
		}
		got := visibleNamesForTest(w)
		if len(got) != len(want) {
			t.Fatalf("%s: got %v, want %v", wave, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s[%d]: got %q, want %q (all=%v)", wave, i, got[i], want[i], got)
			}
		}
	}

	check("p", 1.0, 1, 0.0, []string{"pclk", "nclk"})
	check("1", 1.0, 1, 0.0, []string{"111", "111"})
	check("10", 1.0, 1, 0.0, []string{"111", "111", "1m0", "000"})
	check("23", 1.0, 1, 0.0, []string{"vvv-2", "vvv-2", "vmv-2-3", "vvv-3"})
	check("p", 1.0, 2, 0.0, []string{"pclk", "111", "nclk", "000"})
	check("hp", 1.0, 1, 0.0, []string{"111", "111", "111", "nclk"})
	check("0<1.1", 1.0, 1, 0.0, []string{"000", "000", "0m1", "111", "1m1"})
	check("phnlPHNL", 1.0, 1, 0.0, []string{
		"pclk", "nclk", "pclk", "111", "nclk", "pclk", "nclk", "000",
		"Pclk", "nclk", "Pclk", "111", "Nclk", "pclk", "Nclk", "000",
	})
	check("2", 1.0, 1, 1.0, nil)
	check("hp..", 1.0, 1, 0.0, []string{"111", "111", "111", "nclk", "pclk", "nclk", "pclk", "nclk"})
	check("ln..", 1.0, 1, 0.0, []string{"000", "000", "000", "pclk", "nclk", "pclk", "nclk", "pclk"})
	check("<0.1..>0", 1.0, 1, 0.0, []string{"000", "000", "0m1", "111", "111", "1m0", "000"})
	check("0<..>.", 1.0, 1, 0.0, []string{"000", "000", "000", "000", "000", "000"})

	// Long clock is one run.
	wLong, err := compileWindow("p"+strings.Repeat(".", 9_999), 1.0, 1, 0.0, tooBig*4.0)
	if err != nil || len(wLong.pats) != 1 || wLong.length != 20_000 || wLong.pats[0].times != 10_000 {
		t.Fatalf("long clock run unexpected: err=%v pats=%+v", err, wLong)
	}

	// Gated clock creates 3 pats: held, gated cycle, repeated clock.
	wGated, err := compileWindow("hp"+strings.Repeat(".", 9_998), 1.0, 1, 0.0, tooBig*4.0)
	if err != nil || len(wGated.pats) != 3 {
		t.Fatalf("gated clock pats: err=%v len=%d", err, len(wGated.pats))
	}

	// Bus marker spans and cropping.
	wCrop, err := compileWindow("234", 1.0, 1, 2.5, 2.0)
	if err != nil {
		t.Fatal(err)
	}
	if wCrop.unseen != 1 || len(wCrop.markers) != 2 || wCrop.markers[0] != 28.0 || wCrop.markers[1] != 48.0 ||
		wCrop.markerWidths[0] != 36.0 || wCrop.markerWidths[1] != 4.0 {
		t.Fatalf("cropped markers mismatch: %+v", wCrop)
	}

	// Gap on bar.
	wGap, err := compileWindow("p.|", 1.0, 1, 0.0, tooBig*4.0)
	if err != nil || len(wGap.gaps) != 1 || wGap.gaps[0] != 100.0 {
		t.Fatalf("gap on bar: %+v", wGap)
	}
}

func TestGeomAndViewportBounds(t *testing.T) {
	// Unknown-to-bus transitions keep both bands and request hatch.
	for _, pair := range [2][2]byte{{'x', '3'}, {'3', 'x'}} {
		paint := wavePaint{scheme: &scheme.Light}
		var offsets offsetList
		drawSoft(&paint, &offsets, pair[0], pair[1], 40)
		paint.flushPending()
		svg := string(paint.body)
		if !paint.hatch || !strings.Contains(svg, `fill="url(#xh)"`) || !strings.Contains(svg, `fill="#ffffb4"`) ||
			!strings.Contains(svg, "M40 0L43 0L49 20L60 20M40 20L43 20L49 0L60 0") {
			t.Fatalf("unknown-bus transition mismatch: %s", svg)
		}
	}

	// Clock pattern keeps arrows and horizontal strokes inside tile.
	patBytes := writeClockPattern(nil, 0, clockKey{
		s0: code{kind: codeRiseA}, s1: code{kind: codeHigh}, s2: code{kind: codeFall}, s3: code{kind: codeLow},
	}, scheme.Light.Ink)
	patStr := string(patBytes)
	if !strings.Contains(patStr, `viewBox="-4 -2 40 24"`) ||
		!strings.Contains(patStr, "M-3 12L0 3L3 12Z") ||
		!strings.Contains(patStr, "M-4 20H0M0 20V0H20M20 0V20H36") ||
		strings.Contains(patStr, "overflow=") {
		t.Fatalf("clock pattern mismatch: %s", patStr)
	}

	// Annotation geometry bounded by viewport.
	ou := drawOU(nil, strings.Repeat("2", 10_000), false, 1.0, 5_000.0, 80.0, &scheme.Light)
	if len(ou) >= 1_000 {
		t.Fatalf("drawOU unbounded: %d", len(ou))
	}
	gs := drawGapString(nil, strings.Repeat("| ", 10_000), 2, 1, 10_000, 80.0, &scheme.Light)
	if len(gs) >= 1_000 {
		t.Fatalf("drawGapString unbounded: %d", len(gs))
	}
	gsEmpty := drawGapString(nil, "( ) [ ]", 0, 1, 0, 80.0, &scheme.Light)
	if len(gsEmpty) != 0 {
		t.Fatalf("drawGapString 0 lanes not empty: %s", gsEmpty)
	}
}

func TestRenderBehaviorEdgeCases(t *testing.T) {
	// Long clock is constant paint.
	shortSVG, err := renderString("clk: p...", 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	longSVG, err := renderString("clk: p"+strings.Repeat(".", 9_999), 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	if len(longSVG) >= 8_000 || strings.Contains(string(longSVG), "<use") ||
		!strings.Contains(string(longSVG), `-k0"`) || !strings.Contains(string(longSVG), "H400000") {
		t.Fatalf("long clock unexpected (%d bytes): %s", len(longSVG), longSVG)
	}
	if strings.Count(string(shortSVG), "<pattern") != strings.Count(string(longSVG), "<pattern") {
		t.Fatalf("pattern count differs")
	}

	// Cropped dense waves only paint visible window.
	dense := strings.Repeat("23456789", 1250)
	cropped, err := renderString("@bounds 5000 5005\ndata: "+dense, 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	if len(cropped) >= 12_000 || strings.Count(string(cropped), "<path") >= 40 {
		t.Fatalf("cropped dense wave too large: %d bytes, %d paths", len(cropped), strings.Count(string(cropped), "<path"))
	}

	// Fractional and negative phase canvas extents.
	plain, _ := renderString("clk: p...", 0, &scheme.Light)
	delayed, _ := renderString("clk: p... ; phase=-0.25", 0, &scheme.Light)
	advanced, _ := renderString("clk: p... ; phase=0.125", 0, &scheme.Light)
	if !strings.Contains(string(plain), `width="240"`) ||
		!strings.Contains(string(delayed), `width="250"`) ||
		!strings.Contains(string(advanced), `width="235"`) ||
		!strings.Contains(string(advanced), "translate(-5)") ||
		!strings.Contains(string(advanced), "-lane-crop)") {
		t.Fatalf("phase canvas extents mismatch:\nplain=%s\ndelayed=%s\nadvanced=%s", plain, delayed, advanced)
	}

	// Paths preserve curves, arcs, and native scaling.
	pathSVG, err := renderString("@scale 2\nanalog: path M0,0 C1,0 1,1 2,1 A1,1 30 0 1 3,0 ; period=2", 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pathSVG), "scale(160,-20)") ||
		!strings.Contains(string(pathSVG), `stroke-width="0.006"`) ||
		strings.Contains(string(pathSVG), "vector-effect") ||
		!strings.Contains(string(pathSVG), "A1,1 30 0 1 3,0") {
		t.Fatalf("path SVG mismatch: %s", pathSVG)
	}

	// Inline documents isolate paint IDs and preserve literal "url(#k0)" text.
	aSVG, err := renderString("\"url(#k0)\": p...", 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	bSVG, err := renderString("second: n...", 0, &scheme.Light)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(aSVG, bSVG) || !strings.Contains(string(aSVG), ">url(#k0)<") {
		t.Fatalf("inline isolation mismatch")
	}

	// Special characters & empty diagram format round-trip.
	for _, src := range []string{
		"\"a:b; 🌊\": 23 => \"a # b\" \"line\\n\\u0001\\uD83C\\uDF0A\"\n",
		"@empty\n",
		"@tick 0\n@every -2\n: p...\n",
		"@tick 0.25 0.1\n@bounds 1 2\n@group outer\n  @group inner\n    a: 01\n  @end\n@end\n",
		"p: path M0,0 L1,1\n",
		": ; node=a...b\n@edge a<->b label\n",
	} {
		conv, err := formatString(src)
		if err != nil {
			t.Fatalf("format %q: %v", src, err)
		}
		s1, err := renderString(src, 0, &scheme.Light)
		if err != nil {
			t.Fatalf("render %q: %v", src, err)
		}
		s2, err := renderString(conv, 0, &scheme.Light)
		if err != nil {
			t.Fatalf("render conv %q: %v", conv, err)
		}
		if !bytes.Equal(s1, s2) {
			t.Fatalf("round-trip mismatch for %q -> %q", src, conv)
		}
	}

	// Deterministic fuzzing of malformed native inputs never panics.
	alphabet := []rune{':', ';', '=', '>', '#', '@', '[', ']', '\'', '"', '\\', ' ', '\n', 'p', '.', '0', '波'}
	state := uint64(92761)
	for length := 0; length < 120; length++ {
		for iter := 0; iter < 8; iter++ {
			var b strings.Builder
			b.WriteString("@title fuzz\nclk:")
			for k := 0; k < length; k++ {
				state = state*6364136223846793005 + 1
				b.WriteRune(alphabet[(state>>32)%uint64(len(alphabet))])
			}
			_, _ = renderString(b.String(), 0, &scheme.Light)
		}
	}
	_ = math.Abs(0)
}
