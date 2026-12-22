// Package interfaces adapts wire requests to the public FeatherBrowser client.
package interfaces

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

const MaxMessageBytes = 1 << 20

// Operation is shared by HTTP batch and MCP tool dispatch.
type Operation struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func invalid(message string) *fb.Error { return fb.NewError("INVALID_ARGUMENT", message, false, nil) }

// Decode accepts exactly one JSON value and rejects unknown fields.
func Decode(data []byte, dest any) error {
	if len(data) == 0 {
		data = []byte("{}")
	}
	if !strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		return invalid("expected a JSON object")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dest); err != nil {
		return invalid("invalid JSON: " + err.Error())
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		return invalid("expected one JSON value")
	}
	return nil
}

// result preserves a successful typed result without boxing zero values on errors.
func result[T any](v T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return v, nil
}

// Execute invokes the same typed methods used by the CLI and Go library.
// Remote callers cannot select a browser executable on the server.
func Execute(ctx context.Context, c *fb.Client, op Operation) (any, error) {
	switch op.Method {
	case "search":
		var r fb.SearchRequest
		if err := Decode(op.Params, &r); err != nil {
			return nil, err
		}
		return result(c.Search(ctx, r))
	case "extract":
		var r fb.ExtractRequest
		if err := Decode(op.Params, &r); err != nil {
			return nil, err
		}
		return result(c.Extract(ctx, r))
	case "browse", "interact":
		var r fb.BrowseRequest
		if err := Decode(op.Params, &r); err != nil {
			return nil, err
		}
		if len(r.Actions) > 100 {
			return nil, invalid("at most 100 browser actions are allowed")
		}
		if op.Method == "browse" && len(r.Actions) != 0 {
			return nil, invalid("use interact for browser actions")
		}
		if op.Method == "interact" && len(r.Actions) == 0 {
			return nil, invalid("interact requires actions")
		}
		return result(c.Browse(ctx, r))
	case "crawl":
		var r fb.CrawlRequest
		if err := Decode(op.Params, &r); err != nil {
			return nil, err
		}
		if r.BrowserExecutable != "" {
			return nil, invalid("browser_executable is not accepted over interfaces")
		}
		v, err := c.Crawl(ctx, r)
		if err != nil && v.State == "" {
			return nil, err
		}
		return v, err
	case "recall":
		var r struct {
			ID       string `json:"id"`
			Revision string `json:"revision"`
		}
		if err := Decode(op.Params, &r); err != nil {
			return nil, err
		}
		return result(c.Recall(ctx, r.ID, r.Revision))
	case "local_search":
		var r struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if err := Decode(op.Params, &r); err != nil {
			return nil, err
		}
		if r.Limit == 0 {
			r.Limit = 20
		}
		return result(c.LocalSearch(ctx, r.Query, r.Limit))
	case "doctor":
		var r struct{}
		if err := Decode(op.Params, &r); err != nil {
			return nil, err
		}
		return result(c.Doctor(ctx))
	default:
		return nil, fb.NewError("UNKNOWN_COMMAND", "unknown operation", false, nil)
	}
}

type BatchRequest struct {
	Items   []Operation `json:"items"`
	Workers int         `json:"workers,omitempty"`
}

func RunBatch(ctx context.Context, c *fb.Client, r BatchRequest, progress func(fb.BatchProgress)) ([]fb.BatchItem[any], error) {
	return fb.Batch(ctx, r.Items, fb.BatchOptions{Workers: r.Workers, Progress: progress}, func(ctx context.Context, op Operation) (any, error) {
		return Execute(ctx, c, op)
	})
}
