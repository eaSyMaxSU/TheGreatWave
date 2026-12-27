package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/guide"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStdio(t *testing.T) {
	ctx := t.Context()
	bin := filepath.Join(t.TempDir(), "tgw-mcp.exe")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, bin)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 || !strings.Contains(cs.InitializeResult().Instructions, guide.Examples) {
		t.Fatalf("discovery: %v, %v", tools, err)
	}
	for _, tool := range tools.Tools {
		if tool.InputSchema == nil || tool.OutputSchema == nil {
			t.Errorf("%s missing schema", tool.Name)
		}
	}
	templates, err := cs.ListResourceTemplates(ctx, nil)
	if err != nil || len(templates.ResourceTemplates) != 1 || templates.ResourceTemplates[0].MIMEType != "image/svg+xml" {
		t.Fatalf("resource templates: %v, %v", templates, err)
	}
	call := func(name string, args any, wantError bool) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError != wantError || len(res.Content) == 0 {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		return res
	}
	for _, args := range []map[string]string{{}, {"source": "a: 0", "path": "output.svg"}, {"source": "a: 0", "theme": "blue"}, {"source": "a: 0", "delivery": "file"}} {
		call("tgw_render", args, true)
	}
	call("tgw_check", input{Source: "clk: p", Theme: "dark"}, true)
	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "unknown"}); err == nil {
		t.Fatal("expected protocol error for unknown tool")
	}
	const draft = "@wvf\nclk: p... ; node=.a..\n@edge a->b setup\n"
	for _, name := range []string{"tgw_check", "tgw_render"} {
		bad := call(name, input{Source: draft}, true)
		data, _ := json.Marshal(bad.StructuredContent)
		var failure struct {
			Error tgw.Diagnostic `json:"error"`
		}
		if json.Unmarshal(data, &failure) != nil || failure.Error.Code != "wave.undefined_node" || failure.Error.Byte != 33 || failure.Error.Hint == "" || len(bad.Content) != 1 {
			t.Fatalf("%s: %s", name, data)
		}
	}
	canonical := call("tgw_format", input{Source: "# note\n" + draft}, false)
	wantSource, _ := tgw.ToTGW("# note\n" + draft)
	if canonical.Content[0].(*mcp.TextContent).Text != wantSource || !strings.Contains(wantSource, "# note") {
		t.Fatal("formatter lost comments or required successful rendering")
	}
	fixed := strings.Replace(draft, ".a..", ".a.b", 1)
	call("tgw_check", input{Source: fixed}, false)
	for _, src := range append(strings.Split(strings.TrimSpace(guide.Examples), "\n\n"), fixed) {
		res := call("tgw_render", input{Source: src}, false)
		data, _ := json.Marshal(res.StructuredContent)
		var r rendered
		if err := json.Unmarshal(data, &r); err != nil || r.Kind != src[1:4] || r.URI == "" || len(res.Content) != 2 {
			t.Fatalf("%s: %v", data, err)
		}
		link := res.Content[1].(*mcp.ResourceLink)
		if link.URI != r.URI || link.MIMEType != "image/svg+xml" || strings.Contains(res.Content[0].(*mcp.TextContent).Text, "<svg") {
			t.Fatalf("link: %+v", link)
		}
		read, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: r.URI})
		want, _ := tgw.Render(src)
		if err != nil || len(read.Contents) != 1 || read.Contents[0].MIMEType != link.MIMEType || string(read.Contents[0].Blob) != want || r.Bytes != len(want) {
			t.Fatalf("read %s: %v or wrong image", r.URI, err)
		}
	}
	inline := call("tgw_render", input{Source: fixed, Theme: "dark", Delivery: "inline"}, false)
	var dark []byte
	if err := tgw.RenderThemed(fixed, &dark, 0, &tgw.Dark); err != nil || inline.Content[1].(*mcp.TextContent).Text != string(dark) {
		t.Fatal("wrong inline image")
	}
	for _, tc := range []struct {
		name, code string
		args       input
	}{
		{"tgw_render", "limit.inline", input{Source: "bus: " + strings.Repeat("2345", 250), Delivery: "inline"}},
		{"tgw_check", "limit.source", input{Source: "a: 0" + strings.Repeat(".", maxSource)}},
		{"tgw_check", "limit.work", input{Source: "a: " + strings.Repeat("01", maxWork/2)}},
		{"tgw_render", "limit.svg", input{Source: "bus: " + strings.Repeat("2345", 4000)}},
		{"tgw_format", "limit.format", input{Source: "a: 0" + strings.Repeat(".", maxFormat)}},
	} {
		res := call(tc.name, tc.args, true)
		data, _ := json.Marshal(res.StructuredContent)
		if !bytes.Contains(data, []byte(tc.code)) || len(res.Content) != 1 {
			t.Errorf("expected %s, got %.256s", tc.code, data)
		}
	}
}

func TestResourceLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var store resources
		available := func(uri string) bool {
			_, err := store.read(t.Context(), &mcp.ReadResourceRequest{Params: &mcp.ReadResourceParams{URI: uri}})
			return err == nil
		}
		first := store.put([]byte("one"))
		time.Sleep(lifetime - time.Second)
		second := store.put([]byte("two"))
		if !available(first) || available("file:///image.svg") {
			t.Fatal("wrong resource lookup")
		}
		time.Sleep(time.Second)
		if available(first) || !available(second) {
			t.Fatal("read extended the lifetime or expired a newer image")
		}
		for range maxLinks {
			store.put([]byte("small"))
		}
		if available(second) {
			t.Fatal("link count limit ignored")
		}
		large := make([]byte, maxSVG)
		old := store.put(large)
		for range maxStored / maxSVG {
			store.put(large)
		}
		if available(old) {
			t.Fatal("retained byte limit ignored")
		}
	})
}
