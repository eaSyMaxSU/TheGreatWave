package tgw_test

import (
	"testing"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave"
)

func FuzzDiagram(f *testing.F) {
	seeds := []string{
		"clk: p...\n",
		"@wvf\n@title Transfer\nclk: P... ; period=2\ndata: x3.4 => head \"tail\" ; node=..a.\n@edge a~>a loop\n",
		"@asm\nidle:\n  req=0\n  ? start\n    0 -> idle\n    1 -> wait\nwait:\n  -> idle\n",
		"@hls\n0:\n  + a b -> s\n1:\n  * s c -> y !2\n",
		"@gtl\nand a b -> n1\nnot n1 -> y\n",
		"@empty\n",
		"\ufeffclk: 01..\n",
		"pw: path M0,0 A1,1 0 0,1 2,2\n",
		"// invalid comment\nclk: p\n",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, source string) {
		if !utf8.ValidString(source) {
			return
		}
		d, err := tgw.Parse(source)
		if err != nil {
			return
		}
		var out []byte
		if err := d.RenderInto(&out); err != nil {
			if len(out) != 0 {
				t.Fatalf("non-empty output on render error: %d bytes", len(out))
			}
			return
		}
		if len(out) == 0 {
			t.Fatalf("empty output on successful render")
		}
		var dark []byte
		if err := d.RenderThemed(&dark, 2, &tgw.Dark); err != nil {
			t.Fatalf("dark render failed after light render succeeded: %v", err)
		}
		canon := d.ToTGW()
		if _, err := tgw.Render(canon); err != nil {
			t.Fatalf("canonical ToTGW output failed to re-render: %v\n%s", err, canon)
		}
	})
}
