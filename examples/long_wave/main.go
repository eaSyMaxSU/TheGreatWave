package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eaSyMaxSU/TheGreatWave"
)

func readExample(name string) string {
	for _, dir := range []string{"examples", ".", filepath.Join("..", "..", "examples")} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil {
			return string(data)
		}
	}
	fmt.Fprintf(os.Stderr, "failed to locate examples/%s\n", name)
	os.Exit(1)
	return ""
}

func main() {
	clock := "p" + strings.Repeat(".", 9_999)
	held := "1" + strings.Repeat(".", 9_999)

	var busB strings.Builder
	busB.Grow(10_000)
	for i := 0; i < 10_000; i++ {
		busB.WriteByte(byte('2' + (i % 8)))
	}
	bus := busB.String()

	fmt.Println("Repeated Go renders; warmed caller-owned output buffer.")
	measure("clock 10,000 cycles", "clk: "+clock)
	measure("held 10,000 cycles", "held: "+held)
	measure("bus 1,000 values", "bus: "+bus[:1_000])
	measure("bus 10,000 values, 20 visible", "@bounds 4990 5010\nbus: "+bus)
	measure("ASM", readExample("asm.tgw"))
	measure("HLS", readExample("hls.tgw"))
	measure("gate netlist", readExample("gtl.tgw"))
}

func measure(name, source string) {
	diagram, err := tgw.Parse(source)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s parse: %v\n", name, err)
		os.Exit(1)
	}
	expected, err := tgw.Render(source)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s render: %v\n", name, err)
		os.Exit(1)
	}
	got, err := diagram.Render()
	if err != nil || got != expected {
		fmt.Fprintf(os.Stderr, "%s retained parity mismatch: err=%v\n", name, err)
		os.Exit(1)
	}

	sample(name+", one-shot", func(out *[]byte) {
		if err := tgw.RenderInto(source, out); err != nil {
			panic(err)
		}
	})
	sample(name+", retained layout", func(out *[]byte) {
		if err := diagram.RenderInto(out); err != nil {
			panic(err)
		}
	})
}

var sinkByte byte

func sample(name string, render func(out *[]byte)) {
	var buf []byte
	for i := 0; i < 10; i++ {
		render(&buf)
		if len(buf) > 0 {
			sinkByte ^= buf[0]
		}
	}

	samples := make([]time.Duration, 0, 200)
	started := time.Now()
	for len(samples) < 200 && (len(samples) < 30 || time.Since(started) < time.Second) {
		t0 := time.Now()
		render(&buf)
		samples = append(samples, time.Since(t0))
		if len(buf) > 0 {
			sinkByte ^= buf[len(buf)-1]
		}
	}
	slices.Sort(samples)
	median := samples[len(samples)/2]
	p95 := samples[(len(samples)-1)*95/100]

	runtime.KeepAlive(&buf)
	allocs := testing.AllocsPerRun(50, func() {
		render(&buf)
	})
	var msBefore, msAfter runtime.MemStats
	runtime.ReadMemStats(&msBefore)
	for i := 0; i < 50; i++ {
		render(&buf)
	}
	runtime.ReadMemStats(&msAfter)
	bytesPerOp := (msAfter.TotalAlloc - msBefore.TotalAlloc) / 50

	fmt.Printf(
		"%s: %d bytes, median %.1f us, p95 %.1f us, %.0f allocs/op, %d B/op (%d samples)\n",
		name,
		len(buf),
		float64(median.Nanoseconds())/1000.0,
		float64(p95.Nanoseconds())/1000.0,
		allocs,
		bytesPerOp,
		len(samples),
	)
}
