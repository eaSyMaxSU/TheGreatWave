package wave

import (
	"bytes"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

type waveBenchWorkload struct {
	name   string
	source string
}

func waveBenchWorkloads() []waveBenchWorkload {
	clock10k := "p" + strings.Repeat(".", 9_999)
	held10k := "1" + strings.Repeat(".", 9_999)

	var bus strings.Builder
	bus.Grow(10_000)
	for i := 0; i < 10_000; i++ {
		bus.WriteByte(byte('2' + (i % 8)))
	}
	busStr := bus.String()
	clock100k := "p" + strings.Repeat(".", 99_999)

	return []waveBenchWorkload{
		{name: "clock_10k", source: "clk: " + clock10k},
		{name: "held_10k", source: "held: " + held10k},
		{name: "bus_1k", source: "bus: " + busStr[:1_000]},
		{name: "bus_10k_vis20", source: "@bounds 4990 5010\nbus: " + busStr},
		{name: "clock_100k", source: "clk: " + clock100k},
		{name: "clock_100k_nodeA", source: "clk: " + clock100k + " ; node=A"},
	}
}

func TestBenchmarkWorkloadsParity(t *testing.T) {
	workloads := waveBenchWorkloads()
	var clock100kSVG []byte
	for _, wl := range workloads {
		doc, err := Parse(wl.source)
		if err != nil {
			t.Fatalf("%s parse: %v", wl.name, err)
		}
		layout, err := ComputeLayout(doc)
		if err != nil {
			t.Fatalf("%s layout: %v", wl.name, err)
		}
		svg1, err := WriteThemed(doc, layout, nil, 0, &scheme.Light)
		if err != nil {
			t.Fatalf("%s write: %v", wl.name, err)
		}
		buf := make([]byte, 0, len(svg1))
		svg2, err := WriteThemed(doc, layout, buf, 0, &scheme.Light)
		if err != nil {
			t.Fatalf("%s write reused: %v", wl.name, err)
		}
		if !bytes.Equal(svg1, svg2) {
			t.Fatalf("%s retained buffer mismatch", wl.name)
		}
		if wl.name == "clock_100k" {
			clock100kSVG = svg1
		}
		if wl.name == "clock_100k_nodeA" {
			if !bytes.Equal(svg1, clock100kSVG) {
				t.Fatalf("clock_100k_nodeA != clock_100k")
			}
			if len(svg1) != 2085 {
				t.Fatalf("clock_100k_nodeA bytes = %d, want 2085", len(svg1))
			}
		}
	}
}

func BenchmarkWaveOneShot(b *testing.B) {
	for _, wl := range waveBenchWorkloads() {
		b.Run(wl.name, func(b *testing.B) {
			doc, _ := Parse(wl.source)
			layout, _ := ComputeLayout(doc)
			warm, _ := WriteThemed(doc, layout, nil, 0, &scheme.Light)
			out := make([]byte, 0, len(warm))

			b.ReportAllocs()
			b.SetBytes(int64(len(warm)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				d, err := Parse(wl.source)
				if err != nil {
					b.Fatal(err)
				}
				l, err := ComputeLayout(d)
				if err != nil {
					b.Fatal(err)
				}
				out, err = WriteThemed(d, l, out, 0, &scheme.Light)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkWaveRetained(b *testing.B) {
	for _, wl := range waveBenchWorkloads() {
		b.Run(wl.name, func(b *testing.B) {
			doc, err := Parse(wl.source)
			if err != nil {
				b.Fatal(err)
			}
			layout, err := ComputeLayout(doc)
			if err != nil {
				b.Fatal(err)
			}
			warm, err := WriteThemed(doc, layout, nil, 0, &scheme.Light)
			if err != nil {
				b.Fatal(err)
			}
			out := make([]byte, 0, len(warm))

			b.ReportAllocs()
			b.SetBytes(int64(len(warm)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err = WriteThemed(doc, layout, out, 0, &scheme.Light)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

var formatSink string

func BenchmarkWaveFormat(b *testing.B) {
	for _, wl := range waveBenchWorkloads() {
		b.Run(wl.name, func(b *testing.B) {
			doc, err := Parse(wl.source)
			if err != nil {
				b.Fatal(err)
			}
			formatted := Format(doc)

			b.ReportAllocs()
			b.SetBytes(int64(len(formatted)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				d, err := Parse(wl.source)
				if err != nil {
					b.Fatal(err)
				}
				formatSink = Format(d)
			}
		})
	}
}
