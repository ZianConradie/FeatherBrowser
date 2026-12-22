package interfaces

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

type fixtureProvider struct{}

func (fixtureProvider) Name() string         { return "fixture" }
func (fixtureProvider) Categories() []string { return []string{"general"} }
func (fixtureProvider) Search(ctx context.Context, r fb.ProviderRequest) (fb.ProviderResponse, error) {
	return fb.ProviderResponse{Results: []fb.ProviderResult{{Title: r.Query, URL: "https://example.org/"}}}, ctx.Err()
}

func fixtureClient(t *testing.T) *fb.Client {
	t.Helper()
	cfg := fb.DefaultConfig()
	cfg.Security.AllowPrivateNetwork = true
	cfg.Cache.Dir = ""
	c, err := fb.NewWithSearchProviders(cfg, []fb.SearchProvider{fixtureProvider{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func request(t *testing.T, h http.Handler, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHTTPContractsAndIsolation(t *testing.T) {
	c := fixtureClient(t)
	h, err := NewHTTPHandler(c, HTTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/robots.txt" {
			fmt.Fprint(w, "User-agent: *\nAllow: /\n")
			return
		}
		fmt.Fprint(w, "<html><title>Fixture</title><main><h1>Useful</h1><p>Unique searchable text</p></main></html>")
	}))
	defer server.Close()
	for _, tc := range []struct{ path, body string }{
		{"/v1/search", `{"query":"exact query"}`},
		{"/v1/extract", fmt.Sprintf(`{"url":%q}`, server.URL)},
		{"/v1/browse", fmt.Sprintf(`{"url":%q,"engine":"http"}`, server.URL)},
		{"/v1/crawl", fmt.Sprintf(`{"url":%q,"max_pages":1,"disable_sitemaps":true}`, server.URL)},
		{"/v1/local_search", `{"query":"searchable"}`},
		{"/v1/doctor", `{}`},
	} {
		w := request(t, h, tc.path, tc.body, nil)
		if w.Code != 200 || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body)
		}
	}
	for _, tc := range []struct {
		path, body string
		headers    map[string]string
		status     int
	}{
		{"/v1/search", `{"query":"x","unknown":true}`, nil, 400},
		{"/v1/doctor", "null", nil, 400},
		{"/v1/doctor", "{} {}", nil, 400},
		{"/v1/nope", "{}", nil, 404},
		{"/v1/browse", fmt.Sprintf(`{"url":%q,"actions":[{"type":"click"}]}`, server.URL), nil, 400},
		{"/v1/crawl", fmt.Sprintf(`{"url":%q,"browser_executable":"/tmp/program"}`, server.URL), nil, 400},
		{"/v1/doctor", "{}", map[string]string{"Origin": "http://evil.example"}, 403},
		{"/v1/doctor", "{}", map[string]string{"Content-Type": "text/plain"}, 415},
		{"/v1/doctor", strings.Repeat("x", MaxMessageBytes+1), nil, 413},
	} {
		w := request(t, h, tc.path, tc.body, tc.headers)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("POST", "http://evil.example/v1/doctor", strings.NewReader("{}"))
	r.RemoteAddr = "127.0.0.1:1"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	r = httptest.NewRequest("POST", "http://localhost/v1/doctor", strings.NewReader("{}"))
	r.RemoteAddr = "192.0.2.1:1"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestHTTPAuthAndBatchProgress(t *testing.T) {
	c := fixtureClient(t)
	if _, err := NewHTTPHandler(c, HTTPOptions{External: true}); err == nil {
		t.Fatal("external without token accepted")
	}
	token := strings.Repeat("x", 32)
	h, err := NewHTTPHandler(c, HTTPOptions{External: true, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if w := request(t, h, "/v1/doctor", "{}", map[string]string{"Authorization": "Bearer " + token}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	server := httptest.NewTLSServer(h)
	defer server.Close()
	post := func(path, body, auth, accept string) *http.Response {
		t.Helper()
		req, err := http.NewRequest("POST", server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", auth)
		req.Header.Set("Accept", accept)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	unauth := post("/v1/doctor", "{}", "", "")
	unauth.Body.Close()
	if unauth.StatusCode != 401 {
		t.Fatal(unauth.StatusCode)
	}
	w := post("/v1/batch", `{"items":[{"method":"doctor","params":{}},{"method":"unknown","params":{}}],"workers":2}`, "Bearer "+token, "application/x-ndjson")
	defer w.Body.Close()
	if w.StatusCode != 200 || w.Header.Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("%d", w.StatusCode)
	}
	scan := bufio.NewScanner(w.Body)
	var events []map[string]json.RawMessage
	for scan.Scan() {
		var event map[string]json.RawMessage
		if err := json.Unmarshal(scan.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0]["progress"] == nil || events[2]["result"] == nil || !bytes.Contains(events[2]["result"], []byte("UNKNOWN_COMMAND")) {
		t.Fatalf("%s", events)
	}
}

func TestMCPHandshakeToolsAndErrors(t *testing.T) {
	c := fixtureClient(t)
	input := strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search","arguments":{"query":"unchanged"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"extract","arguments":{"unexpected":1}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"bad"}}`,
		`not json`,
	}, "\n"))
	var out bytes.Buffer
	if err := ServeMCP(context.Background(), c, input, &out); err != nil {
		t.Fatal(err)
	}
	responses := map[string]map[string]json.RawMessage{}
	scan := bufio.NewScanner(&out)
	for scan.Scan() {
		var v map[string]json.RawMessage
		if err := json.Unmarshal(scan.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		responses[string(v["id"])] = v
	}
	if len(responses) != 7 || responses["1"]["error"] == nil || responses["6"]["error"] == nil || responses["null"]["error"] == nil {
		t.Fatalf("%v", responses)
	}
	for _, name := range []string{"search", "extract", "browse", "interact", "crawl", "recall"} {
		if !bytes.Contains(responses["3"]["result"], []byte(`"name":"`+name+`"`)) {
			t.Fatalf("missing %s", name)
		}
	}
	if !bytes.Contains(responses["4"]["result"], []byte("unchanged")) || !bytes.Contains(responses["5"]["result"], []byte(`"isError":true`)) {
		t.Fatalf("%v", responses)
	}
}

func TestMCPCancellationStopsRequest(t *testing.T) {
	c := fixtureClient(t)
	entered := make(chan struct{})
	released := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done(); close(released) }))
	defer server.Close()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() { err := ServeMCP(context.Background(), c, inR, outW); outW.Close(); done <- err }()
	dec := json.NewDecoder(outR)
	send := func(v any) {
		t.Helper()
		if err := json.NewEncoder(inW).Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": MCPVersion, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "test", "version": "1"}}})
	var reply map[string]any
	if err := dec.Decode(&reply); err != nil {
		t.Fatal(err)
	}
	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	send(map[string]any{"jsonrpc": "2.0", "id": "job", "method": "tools/call", "params": map[string]any{"name": "extract", "arguments": map[string]any{"url": server.URL}}})
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	if _, err := io.WriteString(inW, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"job"}}`+"\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-released:
	case <-time.After(5 * time.Second):
		t.Fatal("request not canceled")
	}
	inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	outR.Close()
}

func FuzzDecodeObject(f *testing.F) {
	for _, s := range []string{`{}`, `null`, `{"query":"a"}`, `{} {}`, `{"query":123}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > MaxMessageBytes {
			return
		}
		var r fb.SearchRequest
		if err := Decode([]byte(s), &r); err == nil {
			data, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			var again fb.SearchRequest
			if err := Decode(data, &again); err != nil || r.Query != again.Query {
				t.Fatalf("round trip: %v", err)
			}
		}
	})
}

func TestHTTPPersistentHandles(t *testing.T) {
	c := fixtureClient(t)
	h, err := NewHTTPHandler(c, HTTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			fmt.Fprint(w, "User-agent: *\nAllow: /\n")
			return
		}
		fmt.Fprint(w, "<html><title>Page</title><main>Session content</main></html>")
	}))
	defer server.Close()
	call := func(method string, v any) map[string]json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		w := request(t, h, "/v1/"+method, string(b), nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body)
		}
		var out map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var id string
	open := call("session_open", map[string]string{"engine": "http"})
	if err := json.Unmarshal(open["id"], &id); err != nil || id == "" {
		t.Fatal(open, err)
	}
	nav := call("session_navigate", map[string]string{"id": id, "url": server.URL})
	if !bytes.Contains(nav["text"], []byte("Session content")) {
		t.Fatal(nav)
	}
	stats, err := c.CacheStats(context.Background())
	if err != nil || stats.Entries != 0 {
		t.Fatalf("private session leaked into public storage: %+v %v", stats, err)
	}
	extracted := call("session_extract", map[string]any{"id": id, "extract": map[string]any{"format": "plain", "max_chars": 1000}})
	if !bytes.Contains(extracted["content"], []byte("Session content")) {
		t.Fatal(extracted)
	}
	denied, _ := json.Marshal(map[string]any{"id": id, "url": server.URL, "authorized": false})
	if w := request(t, h, "/v1/session_download", string(denied), nil); w.Code != 403 {
		t.Fatalf("download denial: %d %s", w.Code, w.Body)
	}
	downloaded := call("session_download", map[string]any{"id": id, "url": server.URL, "authorized": true})
	if len(downloaded["data"]) == 0 {
		t.Fatal(downloaded)
	}
	read := call("session_read", map[string]string{"id": id})
	if !bytes.Contains(read["text"], []byte("Session content")) {
		t.Fatal(read)
	}
	tab := call("session_tab_open", map[string]string{"id": id})
	var tabID string
	if err := json.Unmarshal(tab["tab"], &tabID); err != nil || tabID == "" {
		t.Fatal(tab, err)
	}
	call("session_tab_close", map[string]string{"id": id, "tab": tabID})
	call("session_close", map[string]string{"id": id})
	b, _ := json.Marshal(map[string]string{"id": id})
	if w := request(t, h, "/v1/session_read", string(b), nil); w.Code != 404 {
		t.Fatal(w.Code, w.Body)
	}
	job := call("crawl_start", map[string]any{"url": server.URL, "max_pages": 1, "disable_sitemaps": true})
	var jobID string
	if err := json.Unmarshal(job["id"], &jobID); err != nil || jobID == "" {
		t.Fatal(job, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		status := call("crawl_status", map[string]string{"id": jobID})
		if !bytes.Contains(status["state"], []byte("running")) && !bytes.Contains(status["state"], []byte("paused")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("crawl did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	call("crawl_close", map[string]string{"id": jobID})
	if w := request(t, h, "/v1/cache_clear", `{"authorized":false}`, nil); w.Code != 403 {
		t.Fatal(w.Code, w.Body)
	}
	call("cache_clear", map[string]bool{"authorized": true})
}

func TestToolLimiter(t *testing.T) {
	l := newToolLimiter()
	now := l.last
	for i := 0; i < 16; i++ {
		if !l.allow(now) {
			t.Fatal(i)
		}
	}
	if l.allow(now) || !l.allow(now.Add(125*time.Millisecond)) || l.allow(now.Add(125*time.Millisecond)) {
		t.Fatal("incorrect rate limit")
	}
}

func TestBatchRetainsPartialResult(t *testing.T) {
	c := fixtureClient(t)
	_ = c
	got, err := fb.Batch(context.Background(), []int{1}, fb.BatchOptions{}, func(context.Context, int) (string, error) { return "partial", context.DeadlineExceeded })
	if err != nil || got[0].Result == nil || *got[0].Result != "partial" || got[0].Error == nil || got[0].Error.Code != "TIMEOUT" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestMCPModernStatelessRequests(t *testing.T) {
	c := fixtureClient(t)
	meta := `"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}`
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{` + meta + `}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":{` + meta + `}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search","arguments":{"query":"modern"},"_meta":{` + meta + `}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"1900-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"server/discover","params":{}}`,
	}, "\n")
	var out bytes.Buffer
	if err := ServeMCP(context.Background(), c, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	responses := map[string]map[string]json.RawMessage{}
	scan := bufio.NewScanner(&out)
	for scan.Scan() {
		var v map[string]json.RawMessage
		if err := json.Unmarshal(scan.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		responses[string(v["id"])] = v
	}
	for _, id := range []string{"1", "2", "3"} {
		if !bytes.Contains(responses[id]["result"], []byte(`"resultType":"complete"`)) {
			t.Fatalf("%s: %v", id, responses[id])
		}
	}
	if !bytes.Contains(responses["1"]["result"], []byte(MCPModernVersion)) || !bytes.Contains(responses["3"]["result"], []byte("modern")) ||
		!bytes.Contains(responses["4"]["error"], []byte("-32022")) || !bytes.Contains(responses["5"]["error"], []byte("-32602")) || responses["6"]["error"] == nil {
		t.Fatalf("%v", responses)
	}
}

func TestHTTPStreamingCrawlProgress(t *testing.T) {
	c := fixtureClient(t)
	handler, err := NewHTTPHandler(c, HTTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer handler.Close()
	release := make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			fmt.Fprint(w, "User-agent: *\nAllow: /\n")
			return
		}
		select {
		case <-release:
			fmt.Fprint(w, "<html><main>Page</main></html>")
		case <-r.Context().Done():
		}
	}))
	defer target.Close()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	body := fmt.Sprintf(`{"url":%q,"max_pages":1,"disable_sitemaps":true}`, target.URL)
	req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+"/v1/crawl", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/x-ndjson")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	var event map[string]json.RawMessage
	if err := dec.Decode(&event); err != nil {
		close(release)
		t.Fatal(err)
	}
	if event["progress"] == nil {
		close(release)
		t.Fatalf("expected progress: %v", event)
	}
	close(release)
	event = nil
	if err := dec.Decode(&event); err != nil || event["result"] == nil {
		t.Fatalf("result: %v %v", event, err)
	}
}

func TestHTTPRejectsPrivateNetworkByDefault(t *testing.T) {
	cfg := fb.DefaultConfig()
	cfg.Cache.Dir = ""
	c, err := fb.NewWithSearchProviders(cfg, []fb.SearchProvider{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h, err := NewHTTPHandler(c, HTTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	hit := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true; fmt.Fprint(w, "secret") }))
	defer target.Close()
	w := request(t, h, "/v1/extract", fmt.Sprintf(`{"url":%q}`, target.URL), nil)
	if w.Code == 200 || hit || !strings.Contains(w.Body.String(), "PRIVATE_NETWORK_BLOCKED") {
		t.Fatalf("%d %s hit=%v", w.Code, w.Body, hit)
	}
}

func TestMCPModernCrawlProgress(t *testing.T) {
	c := fixtureClient(t)
	release := make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			fmt.Fprint(w, "User-agent: *\nAllow: /\n")
			return
		}
		select {
		case <-release:
			fmt.Fprint(w, "<html><main>Page</main></html>")
		case <-r.Context().Done():
		}
	}))
	defer target.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	defer inW.Close()
	defer outR.Close()
	done := make(chan error, 1)
	go func() { err := ServeMCP(ctx, c, inR, outW); outW.Close(); done <- err }()
	req := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": "crawl", "arguments": map[string]any{"url": target.URL, "max_pages": 1, "disable_sitemaps": true},
		"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": MCPModernVersion, "io.modelcontextprotocol/clientCapabilities": map[string]any{}, "progressToken": "job"},
	}}
	if err := json.NewEncoder(inW).Encode(req); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(outR)
	var msg map[string]any
	if err := dec.Decode(&msg); err != nil || msg["method"] != "notifications/progress" {
		cancel()
		t.Fatalf("progress: %v %v", msg, err)
	}
	close(release)
	msg = nil
	if err := dec.Decode(&msg); err != nil || msg["result"] == nil {
		t.Fatalf("result: %v %v", msg, err)
	}
	inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestHTTPConcurrencyAndDisconnectCancellation(t *testing.T) {
	c := fixtureClient(t)
	h, err := NewHTTPHandler(c, HTTPOptions{MaxConcurrent: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	entered := make(chan struct{})
	stopped := make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done(); close(stopped) }))
	defer target.Close()
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	body := fmt.Sprintf(`{"url":%q}`, target.URL)
	req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+"/v1/extract", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() {
		resp, _ := http.DefaultClient.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		close(done)
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	if w := request(t, h, "/v1/doctor", "{}", nil); w.Code != 429 {
		t.Fatalf("limit: %d %s", w.Code, w.Body)
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream was not canceled")
	}
	<-done
}

func TestPendingHandleDoesNotBlockClose(t *testing.T) {
	h := newHandles()
	life, _, stop, err := h.reserve(context.Background(), "pending", "job")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { h.close(); close(done) }()
	select {
	case <-life.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("close did not cancel startup")
	}
	if err := h.finish(context.Background(), "pending", stop, nil, func() { t.Error("installed after close") }); err != context.Canceled {
		t.Fatal(err)
	}
	h.startWG.Done()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("close did not finish")
	}
}

func TestMCPRejectsIncompleteInitialization(t *testing.T) {
	c := fixtureClient(t)
	in := strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-11-25\"}}\n")
	var out bytes.Buffer
	if err := ServeMCP(context.Background(), c, in, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "-32602") {
		t.Fatal(out.String())
	}
}

func TestRefreshedHandleSurvivesOldTimer(t *testing.T) {
	h := newHandles()
	entry := &sessionHandle{expires: time.Now().Add(time.Hour)}
	entry.timer = time.AfterFunc(time.Hour, func() {})
	defer entry.timer.Stop()
	h.sessions["test"] = entry
	h.expireSession("test", entry)
	if h.sessions["test"] != entry {
		t.Fatal("refreshed session expired early")
	}
	job := &jobHandle{expires: time.Now().Add(time.Hour)}
	job.timer = time.AfterFunc(time.Hour, func() {})
	defer job.timer.Stop()
	h.jobs["test"] = job
	h.expireJob("test", job)
	if h.jobs["test"] != job {
		t.Fatal("refreshed job expired early")
	}
}
