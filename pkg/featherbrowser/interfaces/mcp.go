package interfaces

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

const MCPVersion = "2025-11-25"
const MCPModernVersion = "2026-07-28"

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// schema describes the same JSON fields accepted by the typed request decoder.
func schema(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeOf(fb.Duration(0)) {
		return map[string]any{"type": "string", "description": "Go duration, for example 30s"}
	}
	switch t.Kind() {
	case reflect.Struct:
		props := map[string]any{}
		required := []string{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			tag := strings.Split(f.Tag.Get("json"), ",")
			if !f.IsExported() || len(tag) == 0 || tag[0] == "-" || tag[0] == "" || tag[0] == "browser_executable" {
				continue
			}
			props[tag[0]] = schema(f.Type)
			if len(tag) == 1 || !strings.Contains(f.Tag.Get("json"), "omitempty") {
				required = append(required, tag[0])
			}
		}
		out := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			out["required"] = required
		}
		return out
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": schema(t.Elem())}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int64, reflect.Int32:
		return map[string]any{"type": "integer"}
	default:
		return map[string]any{}
	}
}

func toolsList() []tool {
	type recall struct {
		ID       string `json:"id"`
		Revision string `json:"revision,omitempty"`
	}
	entries := []struct {
		name, description string
		input             any
	}{
		{"search", "Search web providers using the supplied query unchanged.", fb.SearchRequest{}},
		{"extract", "Extract a URL with source attribution and character limits.", fb.ExtractRequest{}},
		{"browse", "Open a temporary browser session and read a URL.", fb.BrowseRequest{}},
		{"interact", "Navigate and perform explicitly authorized browser actions.", fb.BrowseRequest{}},
		{"crawl", "Run a bounded, robots-aware crawl.", fb.CrawlRequest{}},
		{"recall", "Retrieve a locally stored document revision.", recall{}},
	}
	out := make([]tool, 0, len(entries))
	for _, e := range entries {
		inputSchema := schema(reflect.TypeOf(e.input))
		if e.name == "interact" {
			inputSchema["required"] = []string{"url", "actions"}
		}
		if e.name == "browse" {
			delete(inputSchema["properties"].(map[string]any), "actions")
		}
		out = append(out, tool{e.name, e.description, inputSchema})
	}
	return out
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func complete(result map[string]any, modern bool) map[string]any {
	if modern {
		result["resultType"] = "complete"
		result["_meta"] = map[string]any{"io.modelcontextprotocol/serverInfo": map[string]string{"name": "featherbrowser", "version": "0.1.0-dev"}}
	}
	return result
}

// requestEra reads modern metadata without depending on connection state.
func requestEra(params json.RawMessage) (version string, capabilities bool, present bool) {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(params, &p) != nil {
		return "", false, false
	}
	raw, ok := p.Meta["io.modelcontextprotocol/protocolVersion"]
	if !ok {
		_, caps := p.Meta["io.modelcontextprotocol/clientCapabilities"]
		_, info := p.Meta["io.modelcontextprotocol/clientInfo"]
		return "", false, caps || info
	}
	_ = json.Unmarshal(raw, &version)
	var caps map[string]any
	capabilities = json.Unmarshal(p.Meta["io.modelcontextprotocol/clientCapabilities"], &caps) == nil && caps != nil
	return version, capabilities, true
}

// ServeMCP serves modern and handshake-based MCP over newline-delimited JSON
// on stdio. Calls are bounded, independently cancellable and concurrent.
func ServeMCP(ctx context.Context, c *fb.Client, in io.Reader, out io.Writer) error {
	if ctx == nil || c == nil || in == nil || out == nil {
		return invalid("invalid MCP server arguments")
	}
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var writeMu sync.Mutex
	var writeErr error
	send := func(v any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		if writeErr == nil {
			writeErr = json.NewEncoder(out).Encode(v)
			if writeErr != nil {
				cancel()
			}
		}
	}
	respond := func(id json.RawMessage, result any, e *rpcError) {
		if len(id) == 0 {
			id = json.RawMessage("null")
		}
		if e != nil {
			send(map[string]any{"jsonrpc": "2.0", "id": id, "error": e})
			return
		}
		send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			if closer, ok := in.(io.Closer); ok {
				_ = closer.Close()
			}
		case <-done:
		}
	}()
	defer close(done)
	var mu sync.Mutex
	active := map[string]context.CancelFunc{}
	activeTokens := map[string]bool{}
	slots := make(chan struct{}, 8)
	limiter := newToolLimiter()
	var wg sync.WaitGroup
	initialized := false
	negotiated := false
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), MaxMessageBytes+1)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		var req rpcRequest
		if !json.Valid(line) {
			respond(nil, nil, &rpcError{Code: -32700, Message: "Parse error"})
			continue
		}
		if err := json.Unmarshal(line, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" || !validID(req.ID) {
			respond(nil, nil, &rpcError{Code: -32600, Message: "Invalid request"})
			continue
		}
		if len(req.ID) == 0 {
			if req.Method == "notifications/initialized" && negotiated {
				initialized = true
			}
			if req.Method == "notifications/cancelled" {
				var p struct {
					RequestID json.RawMessage `json:"requestId"`
				}
				if json.Unmarshal(req.Params, &p) == nil {
					mu.Lock()
					if stop := active[rpcIDKey(p.RequestID)]; stop != nil {
						stop()
					}
					mu.Unlock()
				}
			}
			continue
		}
		mu.Lock()
		_, duplicate := active[rpcIDKey(req.ID)]
		mu.Unlock()
		if duplicate {
			respond(req.ID, nil, &rpcError{Code: -32600, Message: "Duplicate request ID"})
			continue
		}
		version, capabilities, hasVersion := requestEra(req.Params)
		modern := hasVersion && version == MCPModernVersion
		if hasVersion && version == "" {
			respond(req.ID, nil, &rpcError{Code: -32602, Message: "Protocol version is required"})
			continue
		}
		if hasVersion && !modern {
			respond(req.ID, nil, &rpcError{Code: -32022, Message: "Unsupported protocol version", Data: map[string]any{"supported": []string{MCPModernVersion, MCPVersion}, "requested": version}})
			continue
		}
		if modern && !capabilities || req.Method == "server/discover" && !modern {
			respond(req.ID, nil, &rpcError{Code: -32602, Message: "Modern requests require protocol version and client capabilities"})
			continue
		}
		switch req.Method {
		case "server/discover":
			respond(req.ID, complete(map[string]any{"supportedVersions": []string{MCPModernVersion, MCPVersion}, "capabilities": map[string]any{"tools": map[string]any{}}, "ttlMs": 300000, "cacheScope": "public"}, true), nil)
		case "initialize":
			if modern {
				respond(req.ID, nil, &rpcError{Code: -32601, Message: "Initialize is unavailable in the modern protocol"})
				continue
			}
			var p struct {
				ProtocolVersion string          `json:"protocolVersion"`
				Capabilities    json.RawMessage `json:"capabilities"`
				ClientInfo      json.RawMessage `json:"clientInfo"`
			}
			var caps map[string]any
			var info struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil || p.ProtocolVersion == "" || json.Unmarshal(p.Capabilities, &caps) != nil || caps == nil || json.Unmarshal(p.ClientInfo, &info) != nil || info.Name == "" || info.Version == "" {
				respond(req.ID, nil, &rpcError{Code: -32602, Message: "Invalid initialize parameters"})
				continue
			}
			negotiated = true
			respond(req.ID, map[string]any{"protocolVersion": MCPVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "featherbrowser", "version": "0.1.0-dev"}}, nil)
		case "ping":
			respond(req.ID, complete(map[string]any{}, modern), nil)
		case "tools/list":
			if !modern && !initialized {
				respond(req.ID, nil, &rpcError{Code: -32000, Message: "Initialization required"})
				continue
			}
			response := map[string]any{"tools": toolsList()}
			if modern {
				response["ttlMs"] = 300000
				response["cacheScope"] = "public"
			}
			respond(req.ID, complete(response, modern), nil)
		case "tools/call":
			if !modern && !initialized {
				respond(req.ID, nil, &rpcError{Code: -32000, Message: "Initialization required"})
				continue
			}
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
				Meta      struct {
					ProgressToken json.RawMessage `json:"progressToken"`
				} `json:"_meta"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
				respond(req.ID, nil, &rpcError{Code: -32602, Message: "Invalid tool call"})
				continue
			}
			if len(p.Meta.ProgressToken) > 0 && (!validID(p.Meta.ProgressToken) || string(p.Meta.ProgressToken) == "null") {
				respond(req.ID, nil, &rpcError{Code: -32602, Message: "Invalid progress token"})
				continue
			}
			known := false
			for _, t := range toolsList() {
				if t.Name == p.Name {
					known = true
					break
				}
			}
			if !known {
				respond(req.ID, nil, &rpcError{Code: -32602, Message: "Unknown tool"})
				continue
			}
			if !limiter.allow(time.Now()) {
				respond(req.ID, nil, &rpcError{Code: -33000, Message: "Tool rate limit exceeded"})
				continue
			}
			key := rpcIDKey(req.ID)
			mu.Lock()
			if _, exists := active[key]; exists {
				mu.Unlock()
				respond(req.ID, nil, &rpcError{Code: -32600, Message: "Duplicate request ID"})
				continue
			}
			tokenKey := rpcIDKey(p.Meta.ProgressToken)
			if tokenKey != "" && activeTokens[tokenKey] {
				mu.Unlock()
				respond(req.ID, nil, &rpcError{Code: -32602, Message: "Duplicate progress token"})
				continue
			}
			select {
			case slots <- struct{}{}:
			default:
				mu.Unlock()
				respond(req.ID, nil, &rpcError{Code: -33000, Message: "Too many concurrent calls"})
				continue
			}
			callCtx, stop := context.WithTimeout(ctx, 5*time.Minute)
			active[key] = stop
			if tokenKey != "" {
				activeTokens[tokenKey] = true
			}
			mu.Unlock()
			wg.Add(1)
			go func(req rpcRequest, name string, args, token json.RawMessage) {
				defer wg.Done()
				defer func() {
					stop()
					mu.Lock()
					delete(active, key)
					delete(activeTokens, tokenKey)
					mu.Unlock()
					<-slots
				}()
				lastProgress := -1
				progress := func(n, total int) {
					if callCtx.Err() == nil && len(token) > 0 && n > lastProgress {
						lastProgress = n
						send(map[string]any{"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progressToken": token, "progress": n}})
					}
				}
				var result any
				var err error
				if name == "crawl" && len(token) > 0 {
					result, err = runCrawlProgress(callCtx, c, args, func(s CrawlProgress) { progress(s.Attempted-s.InFlight, 0) })
				} else {
					result, err = Execute(callCtx, c, Operation{Method: name, Params: args})
				}
				if errors.Is(callCtx.Err(), context.Canceled) {
					return
				}
				if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
					err = callCtx.Err()
				}
				if err != nil {
					data, _ := json.Marshal(asError(err))
					reply := map[string]any{"content": []any{map[string]any{"type": "text", "text": string(data)}}, "isError": true}
					if partial, ok := result.(fb.CrawlResponse); ok && partial.State != "" {
						reply["structuredContent"] = partial
					}
					respond(req.ID, complete(reply, modern), nil)
					return
				}
				data, err := json.Marshal(result)
				if err != nil {
					respond(req.ID, nil, &rpcError{Code: -32603, Message: "Serialization failed"})
					return
				}
				respond(req.ID, complete(map[string]any{"content": []any{map[string]any{"type": "text", "text": string(data)}}, "structuredContent": result, "isError": false}, modern), nil)
			}(req, p.Name, p.Arguments, p.Meta.ProgressToken)
		default:
			respond(req.ID, nil, &rpcError{Code: -32601, Message: "Method not found"})
		}
	}
	scanErr := scanner.Err()
	if scanErr != nil {
		cancel()
	}
	// EOF is the portable shutdown signal. Give short calls a chance to
	// finish, then cancel long-running work before exiting.
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	timer := time.NewTimer(time.Second)
	select {
	case <-finished:
	case <-timer.C:
		cancel()
		<-finished
	case <-ctx.Done():
		cancel()
		<-finished
	}
	timer.Stop()
	writeMu.Lock()
	err := writeErr
	writeMu.Unlock()
	if err != nil {
		return err
	}
	if scanErr != nil && !errors.Is(scanErr, context.Canceled) {
		return fmt.Errorf("read MCP stream: %w", scanErr)
	}
	return parent.Err()
}

// toolLimiter bounds invocation bursts independently of the concurrency limit.
type toolLimiter struct {
	tokens float64
	last   time.Time
}

func newToolLimiter() *toolLimiter { return &toolLimiter{tokens: 16, last: time.Now()} }
func (l *toolLimiter) allow(now time.Time) bool {
	elapsed := now.Sub(l.last).Seconds()
	if elapsed > 0 {
		l.tokens = min(16, l.tokens+elapsed*8)
		l.last = now
	}
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}

func rpcIDKey(id json.RawMessage) string {
	if len(id) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(id, &s) == nil && string(id) != "null" {
		return "s:" + s
	}
	if n, err := strconv.ParseInt(string(id), 10, 64); err == nil {
		return "n:" + strconv.FormatInt(n, 10)
	}
	return ""
}

func validID(id json.RawMessage) bool {
	if len(id) == 0 {
		return true
	}
	var s string
	if json.Unmarshal(id, &s) == nil && string(id) != "null" {
		return true
	}
	_, err := strconv.ParseInt(string(id), 10, 64)
	return err == nil
}

// CrawlProgress is a bounded, content-free progress snapshot.
type CrawlProgress struct {
	State     string `json:"state"`
	Attempted int    `json:"attempted"`
	Requests  int    `json:"requests"`
	Bytes     int64  `json:"bytes"`
	Pending   int    `json:"pending"`
	InFlight  int    `json:"in_flight"`
}

func runCrawlProgress(ctx context.Context, c *fb.Client, args json.RawMessage, progress func(CrawlProgress)) (any, error) {
	var r fb.CrawlRequest
	if err := Decode(args, &r); err != nil {
		return nil, err
	}
	if r.BrowserExecutable != "" {
		return nil, invalid("browser_executable is not accepted over interfaces")
	}
	job, err := c.StartCrawl(ctx, r)
	if err != nil {
		return nil, err
	}
	defer job.Cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-job.Done():
			result, err := job.Wait(ctx)
			if err == nil && result.State == "canceled" {
				err = asError(context.Canceled)
			}
			if err == nil && result.State == "limited" && result.Reason == "duration_limit" {
				err = asError(context.DeadlineExceeded)
			}
			return result, err
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			s := job.Snapshot()
			progress(CrawlProgress{State: s.State, Attempted: s.Attempted, Requests: s.Requests, Bytes: s.Bytes, Pending: s.Pending, InFlight: s.InFlight})
		}
	}
}
