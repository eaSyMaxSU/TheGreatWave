package tgw_test

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/guide"
)

func TestReportExamples(t *testing.T) {
	examples := strings.Split(strings.TrimSpace(guide.Examples), "\n\n")
	if len(examples) != 4 {
		t.Fatal("expected four independent diagrams")
	}
	for _, src := range examples {
		d, err := tgw.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		var svg, want []byte
		r, err := d.RenderWithReport(&svg, 2, &tgw.Dark)
		if err != nil || d.RenderThemed(&want, 2, &tgw.Dark) != nil || !bytes.Equal(svg, want) || r.Bytes != len(svg) || r.Facts.Omitted || r.Kind != src[1:4] {
			t.Fatalf("%s: report or SVG mismatch: %+v %v", src, r, err)
		}
		switch r.Kind {
		case "wvf":
			if *r.Facts.Window != (tgw.Window{End: 4, Scale: 1}) || r.Facts.Lanes[1].Wave != "0.1." || r.Facts.Lanes[0].Nodes != ".a.b" || r.Facts.Edges[0] != (tgw.Edge{From: "a", To: "b", Shape: "->", Label: "setup"}) {
				t.Fatalf("incorrect timing: %+v", r.Facts)
			}
		case "asm":
			exits := r.Facts.States[0].Exits
			if exits[0].Target != "idle" || exits[1].Target != "run" || exits[1].Tests[0] != (tgw.Test{Condition: "start", Value: 1, Output: "req=1"}) || r.Facts.States[1].Exits[0].Target != "idle" {
				t.Fatalf("incorrect exits: %+v", r.Facts)
			}
		case "hls":
			if r.Facts.Operations[0] != (tgw.Operation{Operator: "*", Left: "a", Right: "b", Result: "p", Start: 0, Latency: 2, Readable: 2}) || r.Facts.Operations[1].Readable != 3 {
				t.Fatalf("incorrect schedule: %+v", r.Facts)
			}
		case "gtl":
			swapped, err := tgw.Check("@gtl\nmux sel b a -> y")
			if err != nil || swapped.Width != r.Width || swapped.Height != r.Height || swapped.Facts.Gates[0].Data0 != "b" || r.Facts.Gates[0].Select != "sel" || r.Facts.Gates[0].Data0 != "a" || r.Facts.Gates[0].Data1 != "b" || !r.Facts.Gates[0].LiveOut {
				t.Fatalf("mux roles: %+v, swapped: %+v %v", r.Facts, swapped.Facts, err)
			}
		}
	}
}

func TestReportDiagnostics(t *testing.T) {
	const late = "@wvf\nclk: p... ; node=.a..\n@edge a->b setup\n"
	d, err := tgw.Parse(late)
	if err != nil {
		t.Fatal(err)
	}
	out := []byte("stale")
	_, err = d.RenderWithReport(&out, 0, nil)
	diag := tgw.Diagnose(late, err)
	if len(out) != 0 || diag.Code != "wave.undefined_node" || diag.Byte != 33 || diag.Line != 3 || diag.Column != 7 || !strings.Contains(diag.Hint, "node mask") {
		t.Fatalf("late error: %+v, output bytes: %d", diag, len(out))
	}
	if _, err := d.Check(); tgw.Diagnose(late, err) != diag {
		t.Fatalf("different check error: %v", err)
	}
	for _, tc := range []struct{ source, code string }{
		{"\ufeff@wvf\r\n波: p?\r\n", "wave.invalid_symbol"},
		{"\ufeff@tick 1e308 1e308\nclk: p...", "wave.tick_overflow"},
		{"@asm\na:\n  > missing", "asm.unknown_state"},
		{"@asm\na:\n  ? q\n    1 a", "asm.missing_exits"},
		{"@hls\n0:\n  * a b -> p !2\n1:\n  + p 1 -> y", "hls.not_ready"},
		{"@gtl\nmux a b -> y", "gtl.arity"},
		{"@gtl\nnot b -> y\nnot a -> b", "gtl.forward_reference"},
	} {
		_, err := tgw.Check(tc.source)
		var original *tgw.Error
		d := tgw.Diagnose(tc.source, err)
		if !errors.As(err, &original) || d.Code != tc.code || d.Hint == "" || d.Byte != original.Offset || d.Message != original.Message {
			t.Errorf("%s: %+v, %v", tc.source, d, err)
		}
		if tc.code == "wave.invalid_symbol" && (d.Byte != strings.IndexByte(tc.source, '?') || d.Column != 5 || d.Line != 2) {
			t.Errorf("Unicode position: %+v", d)
		}
	}
}

func TestWaveReportReadabilityAndBounds(t *testing.T) {
	const trace = "clk: p..\nbus: 23x => address payload\nack: 0.1\n"
	d, err := tgw.Parse(trace)
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Check()
	if err != nil || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "@scale 2") {
		t.Fatalf("no scale hint: %+v %v", r, err)
	}
	wider, err := tgw.Check("@scale 2\n" + trace)
	if err != nil || len(wider.Warnings) != 0 || !reflect.DeepEqual(wider.Facts.Lanes, r.Facts.Lanes) || wider.Facts.Window.End != 3 {
		t.Fatalf("wider: %+v %v", wider, err)
	}
	r.Facts.Lanes[1].Data[0] = "changed"
	if again, err := d.Check(); err != nil || again.Facts.Lanes[1].Data[0] != "address" {
		t.Fatal("report modified the retained diagram")
	}
	bounded, err := tgw.Check("@bounds 1 3\n" + trace)
	if err != nil || bounded.Facts.Window.Start != 1 || bounded.Facts.Window.End != 3 || len(bounded.Warnings) == 0 || !strings.Contains(bounded.Warnings[0], "detail") {
		t.Fatalf("bounded: %+v %v", bounded, err)
	}
	long, err := tgw.Check("clk: p" + strings.Repeat(".", 99999) + "\nack: 01")
	if err != nil || !long.Facts.Omitted || long.Facts.Window.End != 100000 || len(long.Facts.Lanes) != 1 || long.Facts.Lanes[0].Name != "ack" {
		t.Fatalf("long clock: %+v %v", long.Facts.Window, err)
	}
}
