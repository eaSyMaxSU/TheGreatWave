package tgw

import (
	"errors"
	"sync"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/report"
)

// ReportVersion identifies the JSON report contract independently of Version.
const ReportVersion = 1

// Report describes the exact SVG produced by a successful render, in pixels
// and bytes. Facts are bounded; check Facts.Omitted before assuming completeness.
type Report struct {
	Version  int      `json:"version"`
	Kind     string   `json:"kind"`
	Width    float64  `json:"width"`
	Height   float64  `json:"height"`
	Bytes    int      `json:"bytes"`
	Facts    Facts    `json:"facts"`
	Warnings []string `json:"warnings,omitempty"`
}

// Facts and its record types expose diagram semantics without layout internals.
type (
	Facts     = report.Facts
	Window    = report.Window
	Lane      = report.Lane
	Edge      = report.Edge
	State     = report.State
	Exit      = report.Exit
	Test      = report.Test
	Operation = report.Operation
	Gate      = report.Gate
)

// Diagnostic locates an error in the original source. Byte is zero-based;
// Line and Column count from one, with one column per Unicode code point.
type Diagnostic struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Byte    int    `json:"byte"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

// Diagnose converts a parse or render error to a machine-readable diagnostic.
func Diagnose(source string, err error) Diagnostic {
	if err == nil {
		return Diagnostic{}
	}
	d := Diagnostic{Message: err.Error()}
	var e *Error
	if errors.As(err, &e) && e != nil {
		d.Code, d.Message, d.Hint, d.Byte = e.Code, e.Message, e.Hint, e.Offset
	}
	if d.Code == "" {
		d.Code = "diagram.invalid"
		d.Hint = "Check the syntax at the indicated position against the diagram's example."
	}
	d.Line, d.Column = errs.Position(source, d.Byte)
	return d
}

// Check parses and validates the entire render path, including SVG emission.
func Check(source string) (Report, error) {
	d, err := Parse(source)
	if err != nil {
		return Report{}, err
	}
	return d.Check()
}

var checkBuffers = sync.Pool{New: func() any { return new([]byte) }}

// Check validates a compact light render without returning its SVG.
func (d *Diagram) Check() (Report, error) {
	out := checkBuffers.Get().(*[]byte)
	r, err := d.RenderWithReport(out, 0, nil)
	if cap(*out) <= 1<<20 {
		checkBuffers.Put(out)
	}
	return r, err
}

// RenderWithReport renders once with the same buffer and palette semantics as
// RenderThemed. On failure it returns an empty report and clears the buffer.
func (d *Diagram) RenderWithReport(out *[]byte, indent uint8, s *Scheme) (Report, error) {
	if err := d.RenderThemed(out, indent, s); err != nil {
		return Report{}, err
	}
	r := Report{Version: ReportVersion, Bytes: len(*out)}
	var b report.Builder
	switch d.kind {
	case kindWave:
		r.Kind = "wvf"
		r.Width, r.Height, r.Warnings = d.waveLayout.Report(d.waveDoc, &b)
	case kindAsm:
		r.Kind = "asm"
		r.Width, r.Height = d.asmScene.Report(d.asmChart, &b)
	case kindHls:
		r.Kind = "hls"
		r.Width, r.Height, r.Warnings = d.hlsScene.Report(d.hlsSched, &b)
	case kindGtl:
		r.Kind = "gtl"
		r.Width, r.Height = d.gtlScene.Report(d.gtlNet, &b)
	}
	r.Facts = b.Facts
	return r, nil
}
