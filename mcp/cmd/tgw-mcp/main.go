// Command tgw-mcp exposes the Go renderer over local MCP stdio.
package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/internal/guide"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxSource = 128 << 10
	maxWork   = 32768
	maxSVG    = 4 << 20
	maxInline = 32 << 10
	maxFormat = 64 << 10
)

func main() {
	if err := newServer().Run(context.Background(), &mcp.StdioTransport{MaxLineLength: 1 << 20}); err != nil {
		log.Fatal(err)
	}
}

type input struct {
	Source   string `json:"source"`
	Theme    string `json:"theme,omitempty"`
	Delivery string `json:"delivery,omitempty"`
}

type rendered struct {
	tgw.Report
	URI string `json:"uri,omitempty" jsonschema:"Read this temporary SVG with resources/read. Inline SVG is in the last text block instead."`
}

type formatted struct {
	Source string `json:"source"`
}

func tool(name, description string) *mcp.Tool {
	props := map[string]any{
		"source": map[string]any{"type": "string", "description": "One .tgw document as text (up to 128 KiB), not a path."},
	}
	if name == "tgw_render" {
		props["theme"] = map[string]any{"type": "string", "enum": []string{"light", "dark"}, "default": "light"}
		props["delivery"] = map[string]any{"type": "string", "enum": []string{"link", "inline"}, "default": "link"}
	}
	return &mcp.Tool{
		Name: name, Description: description,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)},
		InputSchema: map[string]any{"type": "object", "properties": props, "required": []string{"source"}, "additionalProperties": false},
	}
}

func newServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "tgw-mcp", Version: tgw.Version}, &mcp.ServerOptions{
		Instructions: "Compare report facts with the requested timing or connectivity. A valid diagram can still show the wrong circuit. If facts.omitted is true, check the source for the rest. Four independent examples:\n" + guide.Examples,
	})
	// Limit work before schema validation. Leave protocol and cancellation
	// notifications free to run while both workers are busy.
	slots := make(chan struct{}, 2)
	s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/call" || method == "resources/read" {
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return next(ctx, method, req)
		}
	})
	var store resources
	s.AddResourceTemplate(&mcp.ResourceTemplate{Name: "Diagram SVG", URITemplate: resourcePrefix + "{id}", MIMEType: svgType,
		Description: "Temporary render. Call tgw_render again if the link expires or is evicted."}, store.read)
	mcp.AddTool(s, tool("tgw_render", "Render a timing diagram (@wvf), state chart (@asm), schedule (@hls) or gate netlist (@gtl). Returns the check report and an SVG resource link valid for up to 5 minutes. Use delivery=inline for SVG up to 32 KiB on tools-only clients. No pre-check needed."), store.render)
	mcp.AddTool(s, tool("tgw_check", "Validate a draft through SVG emission and return dimensions, facts and readability warnings without storing an image. Use tgw_render when you also need the SVG."), check)
	mcp.AddTool(s, tool("tgw_format", "Reprint canonical .tgw text with comments. Formatting only parses the source. Use tgw_check for layout and edge errors."), format)
	return s
}

func parse(ctx context.Context, source string) (*tgw.Diagram, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(source) > maxSource {
		return nil, errs.New(0, "Source exceeds 128 KiB.").With("limit.source", "Split the diagram or use the local CLI.")
	}
	// A long run of dots is one hold or clock pattern. Charge separately
	// for rows and non-repeat bytes before allocating a model or layout.
	if len(source)-strings.Count(source, ".")+32*strings.Count(source, "\n") > maxWork {
		return nil, errs.New(0, "Diagram exceeds the work budget.").With("limit.work", "Reduce rows or transitions, or use the local CLI.")
	}
	d, err := tgw.Parse(source)
	if err != nil {
		return nil, err
	}
	return d, ctx.Err()
}

func failure(source string, err error) *mcp.CallToolResult {
	d := tgw.Diagnose(source, err)
	// Parser errors may list every known signal or quote a long input line.
	for _, field := range []*string{&d.Message, &d.Hint} {
		if len(*field) > 512 {
			n := 512
			for !utf8.RuneStart((*field)[n]) {
				n--
			}
			*field = (*field)[:n] + "…"
		}
	}
	return &mcp.CallToolResult{IsError: true,
		StructuredContent: map[string]any{"version": tgw.ReportVersion, "error": d},
		Content:           []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("%s at %d:%d: %s %s", d.Code, d.Line, d.Column, d.Message, d.Hint)}},
	}
}

func summary(r tgw.Report) *mcp.CallToolResult {
	text := fmt.Sprintf("@%s: %g × %g, %d SVG bytes.", r.Kind, r.Width, r.Height, r.Bytes)
	if r.Facts.Omitted {
		text += " Some facts omitted. See the source for the full diagram."
	}
	for _, warning := range r.Warnings {
		text += " " + warning
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func check(ctx context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, tgw.Report, error) {
	d, err := parse(ctx, in.Source)
	var r tgw.Report
	if err == nil {
		r, err = d.Check()
	}
	if err != nil {
		return failure(in.Source, err), tgw.Report{}, ctx.Err()
	}
	if r.Bytes > maxSVG {
		return failure(in.Source, tooLarge()), tgw.Report{}, nil
	}
	return summary(r), r, ctx.Err()
}

func tooLarge() error {
	return errs.New(0, "SVG exceeds 4 MiB.").With("limit.svg", "Narrow the time window with @bounds or split the diagram.")
}

func (store *resources) render(ctx context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, rendered, error) {
	d, err := parse(ctx, in.Source)
	var palette *tgw.Scheme
	if in.Theme == "dark" {
		palette = &tgw.Dark
	}
	var out []byte
	var result rendered
	if err == nil {
		result.Report, err = d.RenderWithReport(&out, 0, palette)
	}
	if err != nil {
		return failure(in.Source, err), rendered{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, rendered{}, err
	}
	if len(out) > maxSVG {
		return failure(in.Source, tooLarge()), rendered{}, nil
	}
	res := summary(result.Report)
	if in.Delivery == "inline" {
		if len(out) > maxInline {
			return failure(in.Source, errs.New(0, "Inline SVG exceeds 32 KiB.").With("limit.inline", "Use delivery=link or narrow the diagram.")), rendered{}, nil
		}
		res.Content = append(res.Content, &mcp.TextContent{Text: string(out)})
	} else {
		result.URI = store.put(out)
		res.Content = append(res.Content, &mcp.ResourceLink{URI: result.URI, Name: result.Kind + ".svg", MIMEType: svgType, Size: new(int64(len(out)))})
	}
	return res, result, nil
}

func format(ctx context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, formatted, error) {
	d, err := parse(ctx, in.Source)
	if err != nil {
		return failure(in.Source, err), formatted{}, ctx.Err()
	}
	source := d.ToTGW()
	if len(source) > maxFormat {
		return failure(in.Source, errs.New(0, "Canonical source exceeds 64 KiB.").With("limit.format", "Use tgw --convert locally.")), formatted{}, nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: source}}}, formatted{source}, ctx.Err()
}
