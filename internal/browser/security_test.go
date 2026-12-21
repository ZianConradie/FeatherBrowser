package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZianConradie/FeatherBrowser/internal/network"
	"github.com/ZianConradie/FeatherBrowser/internal/security"
	"github.com/chromedp/chromedp"
)

// routeNetwork lets a local fixture stand in for a public origin while
// exercising the actual shared private-address policy for other destinations.
type routeNetwork struct {
	fixture     string
	allow, deny Network
}

func (r routeNetwork) Do(ctx context.Context, q network.Request) (*network.Response, error) {
	if strings.HasPrefix(q.URL, r.fixture+"/") {
		return r.allow.Do(ctx, q)
	}
	return r.deny.Do(ctx, q)
}
func (r routeNetwork) Get(ctx context.Context, u string) (*network.Response, error) {
	return r.Do(ctx, network.Request{Method: "GET", URL: u})
}

func TestChromiumSecurityAndActions(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	fixture, err := os.ReadFile("testdata/compatibility.html")
	if err != nil {
		t.Fatal(err)
	}
	var privateHits, images, posts atomic.Int64
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { privateHits.Add(1); fmt.Fprint(w, "private") }))
	defer private.Close()
	slowStarted := make(chan struct{}, 1)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprintf(w, "%s<script>fetch(%q).catch(()=>{});fetch('/submit',{method:'POST',body:'unauthorized'}).catch(()=>{});</script>", fixture, private.URL+"/secret")
		case "/frame":
			fmt.Fprintf(w, "<iframe src=%q></iframe>", private.URL+"/frame")
		case "/image":
			images.Add(1)
		case "/submit":
			posts.Add(1)
			fmt.Fprint(w, "<title>Submitted</title>")
		case "/next":
			fmt.Fprint(w, "<title>Next</title><p>Next content</p>")
		case "/cookie":
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "secret", Path: "/", MaxAge: 3600})
			fmt.Fprint(w, "cookie set")
		case "/who":
			fmt.Fprint(w, r.Header.Get("Cookie"))
		case "/redirect":
			http.Redirect(w, r, private.URL+"/redirected", http.StatusFound)
		case "/file":
			w.Header().Set("Location", "file:///etc/passwd")
			w.WriteHeader(302)
		case "/attachment":
			w.Header().Set("Content-Disposition", "attachment; filename=x")
			fmt.Fprint(w, "download")
		case "/slow":
			select {
			case slowStarted <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	n := routeNetwork{srv.URL, testNetwork(t, true, false), testNetwork(t, false, false)}
	opts := Options{Engine: "chromium", Headless: true, Executable: exe, MaxRedirects: 3}
	s, err := Open(ctx, n, opts, false, 45*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	page, err := s.Navigate(ctx, "", srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	nodes, axErr := s.Accessibility(ctx, "")
	if axErr != nil || len(nodes) == 0 {
		t.Fatalf("accessibility tree: %v %v", nodes, axErr)
	}
	if !strings.Contains(page.Text, "JavaScript rendered") {
		t.Fatalf("JS not rendered: %+v", page)
	}
	if _, err = s.Act(ctx, "", Action{Type: "click", Ref: page.Elements[0].ID}); !errors.Is(err, ErrAction) {
		t.Fatalf("unauthorized: %v", err)
	}
	if _, err = s.Read(ctx, "", page.Revision); err != nil {
		t.Fatal(err)
	}
	if images.Load() != 0 || privateHits.Load() != 0 || posts.Load() != 0 {
		t.Fatalf("blocked traffic escaped: images=%d private=%d posts=%d", images.Load(), privateHits.Load(), posts.Load())
	}
	var input, button, selectRef string
	for _, e := range page.Elements {
		if e.Role == "textbox" {
			input = e.ID
		}
		if e.Role == "combobox" {
			selectRef = e.ID
		}
		if e.Name == "Submit" {
			button = e.ID
		}
	}
	if input == "" || button == "" || selectRef == "" {
		t.Fatalf("missing controls: %+v", page.Elements)
	}
	page, err = s.Act(ctx, "", Action{Type: "type", Ref: input, Value: "Ada", Authorized: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Act(ctx, "", Action{Type: "select", Ref: selectRef, Value: "Blue", Authorized: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Act(ctx, "", Action{Type: "scroll"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Act(ctx, "", Action{Type: "wait", Value: "1ms"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Act(ctx, "", Action{Type: "click", Ref: button, Authorized: true, AllowSubmit: true, SubmitURL: srv.URL + "/submit"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for posts.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if posts.Load() != 1 {
		t.Fatalf("authorized form posts=%d", posts.Load())
	}
	for _, path := range []string{"/redirect", "/file", "/attachment"} {
		if _, err = s.Navigate(ctx, "", srv.URL+path); err == nil {
			t.Fatalf("%s should fail", path)
		}
	}
	if privateHits.Load() != 0 {
		t.Fatal("private redirect or subresource escaped")
	}
	if _, err = s.Act(ctx, "", Action{Type: "click", Ref: button, Authorized: true}); !errors.Is(err, ErrReference) {
		t.Fatalf("stale reference: %v", err)
	}
	if _, err = s.Navigate(ctx, "", "file:///etc/passwd"); !errors.Is(err, security.ErrInvalidURL) {
		t.Fatal(err)
	}
	if _, err = s.Navigate(ctx, "", srv.URL+"/cookie"); err != nil {
		t.Fatal(err)
	}
	page, err = s.Navigate(ctx, "", srv.URL+"/who")
	if err != nil || !strings.Contains(page.Text, "session=secret") {
		t.Fatalf("cookie missing: %+v %v", page, err)
	}
	other, err := Open(ctx, n, opts, false, 45*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	page, err = other.Navigate(ctx, "", srv.URL+"/who")
	other.Close()
	if err != nil || strings.Contains(page.Text, "session=secret") {
		t.Fatalf("session leaked: %+v %v", page, err)
	}
	short, stop := context.WithTimeout(ctx, 150*time.Millisecond)
	_, err = s.Navigate(short, "", srv.URL+"/slow")
	stop()
	if err == nil {
		t.Fatal("slow navigation did not cancel")
	}
	select {
	case <-slowStarted:
	default:
		t.Fatal("slow request never started")
	}
	if page, err = s.Navigate(ctx, "", srv.URL+"/next"); err != nil || !strings.Contains(page.Text, "Next content") {
		t.Fatalf("navigation after cancellation: %+v %v", page, err)
	}
	root := s.chrome.ctx
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-root.Done():
	default:
		t.Fatal("browser context still alive")
	}
}

func TestChromiumResourceRestoreAndRedirectLimit(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	var images, final atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<title>Resources</title><img src='/image'><p>ready</p>")
		case "/image":
			images.Add(1)
			w.Header().Set("Content-Type", "image/gif")
			_, _ = w.Write([]byte("GIF89a"))
		case "/one":
			http.Redirect(w, r, "/two", 302)
		case "/two":
			http.Redirect(w, r, "/three", 302)
		case "/three":
			final.Add(1)
			fmt.Fprint(w, "finished")
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	s, err := Open(ctx, testNetwork(t, true, false), Options{Engine: "chromium", Headless: true, Executable: exe, Resources: []string{"image"}, MaxRedirects: 1}, false, 45*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.Navigate(ctx, "", srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for images.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if images.Load() == 0 {
		t.Fatal("explicitly restored image was not fetched")
	}
	if _, err = s.Navigate(ctx, "", srv.URL+"/one"); err == nil {
		t.Fatal("redirect limit not enforced")
	}
	if final.Load() != 0 {
		t.Fatal("redirect beyond limit reached destination")
	}
}

func TestChromiumSubmitGrantCannotAuthorizeAnotherEndpoint(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	var evil, submitted atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<form method="POST" action="/submit"><button onclick="fetch('/evil',{method:'POST',body:'unrelated'}).catch(()=>{})">Send</button></form>`)
		case "/evil":
			evil.Add(1)
			fmt.Fprint(w, "unexpected")
		case "/submit":
			submitted.Add(1)
			fmt.Fprint(w, "submitted")
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	s, err := Open(ctx, testNetwork(t, true, false), Options{Engine: "chromium", Headless: true, Executable: exe, MaxRedirects: 3}, false, 45*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	page, err := s.Navigate(ctx, "", srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Elements) == 0 {
		t.Fatal("missing button")
	}
	for _, destination := range []string{"", "file:///tmp/x", "https://example.org/submit"} {
		_, err = s.Act(ctx, "", Action{Type: "click", Ref: page.Elements[0].ID, Authorized: true, AllowSubmit: true, SubmitURL: destination})
		if !errors.Is(err, ErrAction) {
			t.Fatalf("accepted destination %q: %v", destination, err)
		}
	}
	_, err = s.Act(ctx, "", Action{Type: "click", Ref: page.Elements[0].ID, Authorized: true, AllowSubmit: true, SubmitURL: srv.URL + "/submit"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for submitted.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if evil.Load() != 0 {
		t.Fatalf("unrelated POST received: %d", evil.Load())
	}
	if submitted.Load() != 1 {
		t.Fatalf("authorized POST count: %d", submitted.Load())
	}
}

func TestChromiumBackgroundRequestsBlocked(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	var hits atomic.Int64
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); fmt.Fprint(w, "private") }))
	defer private.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<button onclick="window.open('%s/popup')">Open</button>
    <iframe src="%s/frame"></iframe><script>
    fetch(%q,{mode:'no-cors'}).catch(()=>{});
    try {new WebSocket(%q)} catch(e) {}
    try {new Worker('/worker.js')} catch(e) {}
    if (navigator.serviceWorker) navigator.serviceWorker.register('/sw.js').catch(()=>{});
    </script>`, private.URL, private.URL, private.URL+"/fetch", strings.Replace(private.URL, "http:", "ws:", 1)+"/ws")
		case "/worker.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprintf(w, "fetch(%q,{mode:'no-cors'}).catch(()=>{})", private.URL+"/worker")
		case "/sw.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprintf(w, "self.addEventListener('install',e=>e.waitUntil(fetch(%q,{mode:'no-cors'}).catch(()=>{})))", private.URL+"/sw")
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	n := routeNetwork{srv.URL, testNetwork(t, true, false), testNetwork(t, false, false)}
	s, err := Open(ctx, n, Options{Engine: "chromium", Headless: true, Executable: exe, MaxRedirects: 3}, false, 45*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	page, err := s.Navigate(ctx, "", srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Elements) == 0 {
		t.Fatal("missing popup button")
	}
	if _, err = s.Act(ctx, "", Action{Type: "click", Ref: page.Elements[0].ID, Authorized: true}); err != nil {
		t.Fatal(err)
	}
	// Allow asynchronous worker, service-worker, popup and socket attempts to run.
	time.Sleep(time.Second)
	if hits.Load() != 0 {
		t.Fatalf("private endpoint received %d browser requests", hits.Load())
	}
}

func TestChromiumClickNavigationAndHistory(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/next" {
			fmt.Fprint(w, "<title>Next</title><p>Next page</p>")
			return
		}
		fmt.Fprint(w, "<title>Start</title><a href='/next'>Next</a>")
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	s, err := Open(ctx, testNetwork(t, true, false), Options{Engine: "chromium", Headless: true, Executable: exe, MaxRedirects: 3}, false, 45*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	page, err := s.Navigate(ctx, "", srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	page, err = s.Act(ctx, "", Action{Type: "click", Ref: page.Elements[0].ID, Authorized: true})
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "Next" {
		t.Fatalf("click returned stale page: %+v", page)
	}
	page, err = s.Act(ctx, "", Action{Type: "back"})
	if err != nil || page.Title != "Start" {
		t.Fatalf("back: %+v %v", page, err)
	}
	page, err = s.Act(ctx, "", Action{Type: "forward"})
	if err != nil || page.Title != "Next" {
		t.Fatalf("forward: %+v %v", page, err)
	}
}

func TestChromiumSnapshotReferencesStayBounded(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>References</title><button>initial</button>")
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	s, err := Open(ctx, testNetwork(t, true, false), Options{Engine: "chromium", Headless: true, Executable: exe}, false, 45*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.Navigate(ctx, "", srv.URL); err != nil {
		t.Fatal(err)
	}
	tab := s.tabs["1"]
	for range 3 {
		_, err = chromedp.Run(tab.ctx, chromedp.Evaluate[int](`document.body.insertAdjacentHTML('afterbegin','<button>new</button>'.repeat(200)); 1`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Read(ctx, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	size, err := chromedp.Run(tab.ctx, chromedp.Evaluate[int]("window.__featherState.nodes.size"))
	if err != nil {
		t.Fatal(err)
	}
	if size > 200 {
		t.Fatalf("retained %d element references", size)
	}
}
