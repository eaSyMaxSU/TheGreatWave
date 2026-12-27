package main

import (
	"context"
	"crypto/rand"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	resourcePrefix = "tgw://svg/"
	svgType        = "image/svg+xml"
	maxStored      = 16 << 20
	maxLinks       = 32
	lifetime       = 5 * time.Minute
)

type resource struct {
	uri     string
	svg     []byte
	expires time.Time
}

// Each local server owns one FIFO. Reads never extend a link's lifetime.
type resources struct {
	mu    sync.Mutex
	items []resource
	bytes int
}

func (s *resources) put(svg []byte) string {
	uri := resourcePrefix + rand.Text()
	// Own only the emitted bytes, not the writer's spare capacity.
	data := make([]byte, len(svg))
	copy(data, svg)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for len(s.items) > 0 && (len(s.items) >= maxLinks || s.bytes+len(data) > maxStored || !now.Before(s.items[0].expires)) {
		s.bytes -= len(s.items[0].svg)
		s.items[0] = resource{}
		s.items = s.items[1:]
	}
	s.items = append(s.items, resource{uri, data, now.Add(lifetime)})
	s.bytes += len(data)
	return uri
}

func (s *resources) read(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range s.items {
		if entry.uri == req.Params.URI && time.Now().Before(entry.expires) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: entry.uri, MIMEType: svgType, Blob: entry.svg}}}, ctx.Err()
		}
	}
	return nil, &jsonrpc.Error{Code: mcp.CodeResourceNotFound, Message: "SVG link expired or unavailable. Call tgw_render again."}
}
