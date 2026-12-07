package tgw_test

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave"
)

func checkRenderInvariants(t *testing.T, source string, indent uint8, requireValid bool) {
	t.Helper()
	d, err := tgw.Parse(source)
	if err != nil {
		if requireValid {
			t.Fatalf("grammar-valid input failed Parse: %v\n%s", err, source)
		}
		var out []byte = []byte("stale")
		if rerr := tgw.RenderInto(source, &out); rerr == nil || len(out) != 0 {
			t.Fatalf("RenderInto on parse error: err=%v len(out)=%d", rerr, len(out))
		}
		return
	}
	out := []byte("stale")
	if err := d.RenderInto(&out); err != nil {
		if len(out) != 0 {
			t.Fatalf("non-empty output on render error: %d bytes", len(out))
		}
		if requireValid {
			t.Fatalf("grammar-valid input failed RenderInto: %v\n%s", err, source)
		}
		return
	}
	svg := string(out)
	if len(svg) == 0 || !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("malformed SVG output (%d bytes)", len(svg))
	}

	var dark []byte
	if err := d.RenderThemed(&dark, indent, &tgw.Dark); err != nil {
		t.Fatalf("dark render (indent=%d) failed after light render succeeded: %v", indent, err)
	}
	darkTrimmed := strings.TrimSuffix(string(dark), "\n")
	if len(darkTrimmed) == 0 || !strings.HasPrefix(darkTrimmed, "<svg ") || !strings.HasSuffix(darkTrimmed, "</svg>") {
		t.Fatalf("malformed dark SVG output (%d bytes)", len(dark))
	}

	canon := d.ToTGW()
	canonTwice, err := tgw.ToTGW(canon)
	if err != nil {
		t.Fatalf("ToTGW(canon) failed: %v\n%s", err, canon)
	}
	if canonTwice != canon {
		t.Fatalf("ToTGW not idempotent:\nfirst:\n%s\nsecond:\n%s", canon, canonTwice)
	}
	rerendered, err := tgw.Render(canon)
	if err != nil {
		t.Fatalf("Render(canon) failed: %v\n%s", err, canon)
	}
	if rerendered != svg {
		t.Fatalf("Render(ToTGW) != Render(source) (%d B vs %d B)\ncanon:\n%s", len(rerendered), len(svg), canon)
	}

	crlf := strings.ReplaceAll(canon, "\n", "\r\n")
	if crlfSVG, err := tgw.Render(crlf); err != nil || crlfSVG != svg {
		t.Fatalf("CRLF render mismatch: err=%v", err)
	}
	if bomSVG, err := tgw.Render("\ufeff" + canon); err != nil || bomSVG != svg {
		t.Fatalf("BOM render mismatch: err=%v", err)
	}
}

// FuzzDiagram fuzzes arbitrary and malformed byte strings (including invalid
// UTF-8) against Parse, Render, RenderThemed, and ToTGW.
func FuzzDiagram(f *testing.F) {
	seeds := []string{
		"clk: p...\n",
		"@wvf\n@title Transfer\n@tick 0 1\n@scale 2\n@group Master\n  clk: P... ; period=2\n  data: x3.4 => head \"tail\" ; phase=.25 ; node=..a.b\n@end\n@edge a~>b delay\n",
		"@wvf\n@bounds 1 4\n@every 0.5\nclk: <0.1..>p|n ; node=.a.[mid]\n@edge a->mid\n",
		"@asm\n@title Handshake\nidle:\n  req=0\n  ? start\n    0 idle\n    1 (req=1) wait\nwait:\n  ack=1\n  > idle\n",
		"@hls\n@title Pipeline\n0:\n  + a b -> s\n  * c d -> p !2\n1:\n  + s e -> t\n2:\n  / t p -> y !3\n",
		"@gtl\n@title Netlist\nxor a b -> d\nnot d -> nd\nmux nd a b -> y\n",
		"@empty\n",
		"\ufeffclk: 01..\n",
		"clk: p...\r\n\"时钟: 🌊\": 23 => \"a # b\" \"line\\n2\"\r\n",
		"pw: path M0,0 C1,0 1,1 2,1 A1,1 30 0 1 3,0\n",
		"// invalid comment\nclk: p\n",
		"@tick 1e308 1e308\nclk: p...\n",
		string([]byte{0xff, 0xfe, 'c', 'l', 'k', ':', ' ', 'p', '\n'}),
	}
	for _, s := range seeds {
		f.Add(s, uint8(2))
	}

	f.Fuzz(func(t *testing.T, source string, indent uint8) {
		if !utf8.ValidString(source) {
			// Must never panic on invalid UTF-8; if Parse fails, out must stay empty.
			var out []byte = []byte("stale")
			if err := tgw.RenderInto(source, &out); err != nil && len(out) != 0 {
				t.Fatalf("non-empty out on invalid UTF-8 error")
			}
			_, _ = tgw.ToTGW(source)
			return
		}
		checkRenderInvariants(t, source, indent, false)
	})
}

// FuzzGrammarValid synthesizes grammar-valid variations across all four diagram
// types (@wvf, @asm, @hls, @gtl) and verifies full render/format/theme/CRLF/BOM
// invariants.
func FuzzGrammarValid(f *testing.F) {
	f.Add(uint8(0), uint8(2), []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10})
	f.Add(uint8(1), uint8(0), []byte{3, 1, 4, 1, 5, 9, 2, 6, 5, 3})
	f.Add(uint8(2), uint8(4), []byte{2, 7, 1, 8, 2, 8, 1, 8, 2, 8})
	f.Add(uint8(3), uint8(255), []byte{5, 4, 3, 2, 1, 0, 6, 7, 8, 9})

	f.Fuzz(func(t *testing.T, kind uint8, indent uint8, data []byte) {
		if len(data) < 4 {
			return
		}
		b := func(i int) byte { return data[i%len(data)] }
		var src string
		switch kind % 4 {
		case 0:
			src = buildValidWave(b)
		case 1:
			src = buildValidASM(b)
		case 2:
			src = buildValidHLS(b)
		case 3:
			src = buildValidGTL(b)
		}
		checkRenderInvariants(t, src, indent, true)
	})
}

func buildValidWave(b func(int) byte) string {
	var sb strings.Builder
	sb.WriteString("@wvf\n")
	if b(0)&1 != 0 {
		sb.WriteString("@title \"Wave & <demo>\"\n")
	}
	if b(0)&2 != 0 {
		fmt.Fprintf(&sb, "@scale %d\n", 1+int(b(1)%3))
	}
	if b(0)&4 != 0 {
		fmt.Fprintf(&sb, "@tick %d\n", int(b(2)%5))
	}
	if b(0)&8 != 0 {
		start := int(b(3) % 3)
		end := start + 1 + int(b(4)%5)
		fmt.Fprintf(&sb, "@bounds %d %d\n", start, end)
	}
	grouped := b(0)&16 != 0
	if grouped {
		sb.WriteString("@group Bus\n")
	}
	waveSyms := "pPnNhHlL01xduz=23456789.|"
	lanes := 1 + int(b(5)%4)
	for lane := 0; lane < lanes; lane++ {
		if grouped {
			sb.WriteString("  ")
		}
		if lane == lanes-1 && b(0)&32 != 0 {
			sb.WriteString("analog: path M0,0 L1,1 C1.5,1 1.5,0 2,0 A0.5,0.5 0 0 1 3,0\n")
			continue
		}
		fmt.Fprintf(&sb, "s%d: ", lane)
		wlen := 2 + int(b(6+lane)%10)
		busVals := 0
		for j := 0; j < wlen; j++ {
			ch := waveSyms[int(b(10+lane*7+j))%len(waveSyms)]
			if j == 0 && (ch == '.' || ch == '|') {
				ch = 'p'
			}
			sb.WriteByte(ch)
			if ch == '=' || (ch >= '2' && ch <= '9') {
				busVals++
			}
		}
		if busVals > 0 {
			sb.WriteString(" =>")
			for k := 0; k < busVals; k++ {
				fmt.Fprintf(&sb, " d%d", k)
			}
		}
		if b(20+lane)&1 != 0 {
			fmt.Fprintf(&sb, " ; period=%d", 1+int(b(24+lane)%2))
		}
		if b(20+lane)&2 != 0 {
			phases := []string{"0", "0.25", "-0.5", "0.5"}
			fmt.Fprintf(&sb, " ; phase=%s", phases[int(b(28+lane))%len(phases)])
		}
		if lane == 0 {
			sb.WriteString(" ; node=.a.b")
		}
		sb.WriteByte('\n')
	}
	if grouped {
		sb.WriteString("@end\n")
	}
	if b(0)&64 != 0 && !(lanes == 1 && b(0)&32 != 0) {
		conns := []string{"->", "~>", "<->", "-|>", "+"}
		fmt.Fprintf(&sb, "@edge a%sb lbl\n", conns[int(b(31))%len(conns)])
	}
	return sb.String()
}

func buildValidASM(b func(int) byte) string {
	var sb strings.Builder
	sb.WriteString("@asm\n")
	if b(0)&1 != 0 {
		sb.WriteString("@title \"ASM demo\"\n\n")
	}
	states := 1 + int(b(1)%5)
	for s := 0; s < states; s++ {
		fmt.Fprintf(&sb, "s%d:\n", s)
		moore := int(b(2+s) % 3)
		for m := 0; m < moore; m++ {
			fmt.Fprintf(&sb, "  out%d=%d\n", m, int(b(8+s+m)%2))
		}
		t0 := int(b(12+s)) % states
		t1 := int(b(16+s)) % states
		if b(20+s)&1 == 0 {
			fmt.Fprintf(&sb, "  > s%d\n", t0)
		} else {
			fmt.Fprintf(&sb, "  ? cond%d\n", s)
			if b(24+s)&1 != 0 {
				fmt.Fprintf(&sb, "    0 (m0=1) s%d\n", t0)
			} else {
				fmt.Fprintf(&sb, "    0 s%d\n", t0)
			}
			fmt.Fprintf(&sb, "    1 s%d\n", t1)
		}
		if s+1 < states {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func buildValidHLS(b func(int) byte) string {
	var sb strings.Builder
	sb.WriteString("@hls\n")
	if b(0)&1 != 0 {
		sb.WriteString("@title \"HLS demo\"\n\n")
	}
	ops := []byte{'+', '-', '*', '/'}
	cycles := 1 + int(b(1)%5)
	ready := []string{"a", "b", "c", "d"}
	type pending struct {
		name  string
		ready int
	}
	var inflight []pending
	resIdx := 0
	for c := 0; c < cycles; c++ {
		for _, p := range inflight {
			if p.ready <= c {
				ready = append(ready, p.name)
			}
		}
		fmt.Fprintf(&sb, "%d:\n", c)
		count := 1 + int(b(2+c)%3)
		for k := 0; k < count; k++ {
			op := ops[int(b(10+c*4+k))%len(ops)]
			lhs := ready[int(b(14+c*4+k))%len(ready)]
			rhs := ready[int(b(18+c*4+k))%len(ready)]
			lat := 1 + int(b(22+c*4+k)%3)
			name := fmt.Sprintf("r%d", resIdx)
			resIdx++
			if lat > 1 {
				fmt.Fprintf(&sb, "  %c %s %s -> %s !%d\n", op, lhs, rhs, name, lat)
			} else {
				fmt.Fprintf(&sb, "  %c %s %s -> %s\n", op, lhs, rhs, name)
			}
			inflight = append(inflight, pending{name: name, ready: c + lat})
		}
	}
	return sb.String()
}

func buildValidGTL(b func(int) byte) string {
	var sb strings.Builder
	sb.WriteString("@gtl\n")
	if b(0)&1 != 0 {
		sb.WriteString("@title \"GTL demo\"\n\n")
	}
	gates := []string{"and", "or", "not", "nand", "nor", "xor", "xnor", "mux"}
	nets := []string{"a", "b", "c", "0", "1"}
	count := 1 + int(b(1)%8)
	for i := 0; i < count; i++ {
		g := gates[int(b(2+i))%len(gates)]
		out := fmt.Sprintf("n%d", i)
		switch g {
		case "not":
			in0 := nets[int(b(10+i))%len(nets)]
			fmt.Fprintf(&sb, "not %s -> %s\n", in0, out)
		case "mux":
			s := nets[int(b(10+i))%len(nets)]
			d0 := nets[int(b(18+i))%len(nets)]
			d1 := nets[int(b(26+i))%len(nets)]
			fmt.Fprintf(&sb, "mux %s %s %s -> %s\n", s, d0, d1, out)
		default:
			in0 := nets[int(b(10+i))%len(nets)]
			in1 := nets[int(b(18+i))%len(nets)]
			fmt.Fprintf(&sb, "%s %s %s -> %s\n", g, in0, in1, out)
		}
		nets = append(nets, out)
	}
	return sb.String()
}
