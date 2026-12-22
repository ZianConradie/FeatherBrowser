package interfaces

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

// HTTP handles are process-local and scoped to one handler. They are not
// credentials. Clients sharing an API token share access to its handles.
type handles struct {
	mu       sync.Mutex
	closed   bool
	starting map[string]pendingHandle
	startWG  sync.WaitGroup
	sessions map[string]*sessionHandle
	jobs     map[string]*jobHandle
}
type pendingHandle struct {
	kind   string
	cancel context.CancelFunc
}

type sessionHandle struct {
	session *fb.BrowserSession
	cancel  context.CancelFunc
	timer   *time.Timer
	expires time.Time
}
type jobHandle struct {
	job     *fb.CrawlJob
	cancel  context.CancelFunc
	timer   *time.Timer
	expires time.Time
}

func newHandles() *handles {
	return &handles{starting: map[string]pendingHandle{}, sessions: map[string]*sessionHandle{}, jobs: map[string]*jobHandle{}}
}
func handleID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func missing() error { return fb.NewError("HANDLE_NOT_FOUND", "unknown or expired handle", false, nil) }
func handleLimit() error {
	return fb.NewError("RATE_LIMITED", "server handle limit reached", true, nil)
}

func (h *handles) close() {
	h.mu.Lock()
	h.closed = true
	for _, p := range h.starting {
		p.cancel()
	}
	sessions, jobs := h.sessions, h.jobs
	h.sessions = map[string]*sessionHandle{}
	h.jobs = map[string]*jobHandle{}
	for _, s := range sessions {
		s.timer.Stop()
	}
	for _, j := range jobs {
		j.timer.Stop()
	}
	h.mu.Unlock()
	for _, s := range sessions {
		s.cancel()
		_ = s.session.Close()
	}
	for _, j := range jobs {
		j.cancel()
		j.job.Cancel()
		_, _ = j.job.Wait(context.Background())
	}
	h.startWG.Wait()
}

// Reserve capacity before starting work without holding the handle lock.
func (h *handles) reserve(ctx context.Context, id, kind string) (context.Context, context.CancelFunc, func() bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	count, limit := len(h.sessions), 4
	if kind == "job" {
		count, limit = len(h.jobs), 16
	}
	for _, p := range h.starting {
		if p.kind == kind {
			count++
		}
	}
	if h.closed || count >= limit {
		return nil, nil, nil, handleLimit()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, cancel)
	h.starting[id] = pendingHandle{kind, cancel}
	h.startWG.Add(1)
	return life, cancel, stop, nil
}

func (h *handles) finish(ctx context.Context, id string, stop func() bool, err error, install func()) error {
	stopped := stop()
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.starting, id)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if h.closed || !stopped {
		return context.Canceled
	}
	install()
	return nil
}

func (h *handles) execute(ctx context.Context, c *fb.Client, method string, data []byte) (any, error, bool) {
	switch method {
	case "session_open":
		var r struct {
			Engine string `json:"engine,omitempty"`
		}
		if err := Decode(data, &r); err != nil {
			return nil, err, true
		}
		id, err := handleID()
		if err != nil {
			return nil, err, true
		}
		life, cancel, stop, err := h.reserve(ctx, id, "session")
		if err != nil {
			return nil, err, true
		}
		defer h.startWG.Done()
		session, err := c.OpenBrowser(life, fb.BrowserOptions{Engine: r.Engine, Private: true})
		err = h.finish(ctx, id, stop, err, func() {
			entry := &sessionHandle{session: session, cancel: cancel}
			entry.expires = time.Now().Add(5 * time.Minute)
			entry.timer = time.AfterFunc(5*time.Minute, func() { h.expireSession(id, entry) })
			h.sessions[id] = entry
		})
		if err != nil {
			cancel()
			if session != nil {
				_ = session.Close()
			}
			return nil, err, true
		}
		return map[string]string{"id": id}, nil, true
	case "session_navigate", "session_read", "session_action", "session_tab_open", "session_tab_close", "session_screenshot", "session_extract", "session_accessibility", "session_download", "session_close":
		var r struct {
			ID         string            `json:"id"`
			Tab        string            `json:"tab,omitempty"`
			URL        string            `json:"url,omitempty"`
			Previous   string            `json:"previous,omitempty"`
			Action     fb.BrowserAction  `json:"action,omitempty"`
			Extract    fb.ExtractRequest `json:"extract,omitempty"`
			Authorized bool              `json:"authorized,omitempty"`
		}
		if err := Decode(data, &r); err != nil {
			return nil, err, true
		}
		if method == "session_close" {
			if !h.removeSession(r.ID) {
				return nil, missing(), true
			}
			return map[string]bool{"closed": true}, nil, true
		}
		h.mu.Lock()
		entry := h.sessions[r.ID]
		if entry != nil {
			entry.expires = time.Now().Add(5 * time.Minute)
			entry.timer.Reset(5 * time.Minute)
		}
		h.mu.Unlock()
		if entry == nil {
			return nil, missing(), true
		}
		s := entry.session
		switch method {
		case "session_navigate":
			v, e := s.Navigate(ctx, r.Tab, r.URL)
			return v, e, true
		case "session_read":
			v, e := s.Read(ctx, r.Tab, r.Previous)
			return v, e, true
		case "session_action":
			v, e := s.Act(ctx, r.Tab, r.Action)
			return v, e, true
		case "session_tab_open":
			v, e := s.NewTab(ctx)
			return map[string]string{"tab": v}, e, true
		case "session_tab_close":
			e := s.CloseTab(ctx, r.Tab)
			return map[string]bool{"closed": e == nil}, e, true
		case "session_screenshot":
			v, e := s.Screenshot(ctx, r.Tab)
			return map[string][]byte{"png": v}, e, true
		case "session_extract":
			v, e := s.Extract(ctx, r.Tab, r.Extract)
			return v, e, true
		case "session_accessibility":
			v, e := s.Accessibility(ctx, r.Tab)
			return v, e, true
		case "session_download":
			if !r.Authorized {
				return nil, fb.NewError("ACTION_DENIED", "download requires authorization", false, nil), true
			}
			data, e := s.DownloadBytes(ctx, r.URL, true)
			if e != nil {
				return nil, e, true
			}
			if len(data) > 8<<20 {
				return nil, fb.NewError("STORAGE_LIMIT", "download exceeds 8 MiB interface limit", false, nil), true
			}

			return map[string][]byte{"data": data}, nil, true
		}
	case "crawl_start":
		var r fb.CrawlRequest
		if err := Decode(data, &r); err != nil {
			return nil, err, true
		}
		if r.BrowserExecutable != "" {
			return nil, invalid("browser_executable is not accepted over interfaces"), true
		}
		id, err := handleID()
		if err != nil {
			return nil, err, true
		}
		life, cancel, stop, err := h.reserve(ctx, id, "job")
		if err != nil {
			return nil, err, true
		}
		defer h.startWG.Done()
		job, err := c.StartCrawl(life, r)
		err = h.finish(ctx, id, stop, err, func() {
			entry := &jobHandle{job: job, cancel: cancel}
			entry.expires = time.Now().Add(time.Hour)
			entry.timer = time.AfterFunc(time.Hour, func() { h.expireJob(id, entry) })
			h.jobs[id] = entry
		})
		if err != nil {
			cancel()
			if job != nil {
				job.Cancel()
				_, _ = job.Wait(context.Background())
			}
			return nil, err, true
		}
		return map[string]string{"id": id}, nil, true
	case "crawl_status", "crawl_pause", "crawl_resume", "crawl_cancel", "crawl_close":
		var r struct {
			ID string `json:"id"`
		}
		if err := Decode(data, &r); err != nil {
			return nil, err, true
		}
		if method == "crawl_close" {
			if !h.removeJob(r.ID) {
				return nil, missing(), true
			}
			return map[string]bool{"closed": true}, nil, true
		}
		h.mu.Lock()
		entry := h.jobs[r.ID]
		if entry != nil {
			entry.expires = time.Now().Add(time.Hour)
			entry.timer.Reset(time.Hour)
		}
		h.mu.Unlock()
		if entry == nil {
			return nil, missing(), true
		}
		switch method {
		case "crawl_pause":
			return map[string]bool{"changed": entry.job.Pause()}, nil, true
		case "crawl_resume":
			return map[string]bool{"changed": entry.job.Resume()}, nil, true
		case "crawl_cancel":
			entry.cancel()
			entry.job.Cancel()
			return map[string]bool{"canceled": true}, nil, true
		default:
			return entry.job.Snapshot(), nil, true
		}
	case "cache_stats":
		var r struct{}
		if err := Decode(data, &r); err != nil {
			return nil, err, true
		}
		v, e := c.CacheStats(ctx)
		return v, e, true
	case "cache_clear":
		var r struct {
			Authorized  bool `json:"authorized"`
			ExpiredOnly bool `json:"expired_only,omitempty"`
		}
		if err := Decode(data, &r); err != nil {
			return nil, err, true
		}
		if !r.Authorized {
			return nil, fb.NewError("ACTION_DENIED", "cache clear requires authorization", false, nil), true
		}
		err := c.ClearCache(ctx, r.ExpiredOnly)
		return map[string]bool{"cleared": err == nil}, err, true
	case "revisions":
		var r struct {
			ID string `json:"id"`
		}
		if err := Decode(data, &r); err != nil {
			return nil, err, true
		}
		v, e := c.Revisions(ctx, r.ID)
		return v, e, true
	case "diff":
		var r struct {
			ID   string `json:"id"`
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := Decode(data, &r); err != nil {
			return nil, err, true
		}
		v, e := c.DiffDocuments(ctx, r.ID, r.From, r.To)
		return v, e, true
	}
	return nil, nil, false
}
func (h *handles) removeSession(id string) bool {
	h.mu.Lock()
	entry := h.sessions[id]
	if entry != nil {
		delete(h.sessions, id)
		entry.timer.Stop()
	}
	h.mu.Unlock()
	if entry != nil {
		entry.cancel()
		_ = entry.session.Close()
	}
	return entry != nil
}
func (h *handles) removeJob(id string) bool {
	h.mu.Lock()
	entry := h.jobs[id]
	if entry != nil {
		delete(h.jobs, id)
		entry.timer.Stop()
	}
	h.mu.Unlock()
	if entry != nil {
		entry.cancel()
		entry.job.Cancel()
		_, _ = entry.job.Wait(context.Background())
	}
	return entry != nil
}

// A timer callback may already be running when a handle is refreshed.
// Recheck the deadline under the same lock used to refresh the handle.
func (h *handles) expireSession(id string, entry *sessionHandle) {
	h.mu.Lock()
	if h.sessions[id] != entry {
		h.mu.Unlock()
		return
	}
	if remaining := time.Until(entry.expires); remaining > 0 {
		entry.timer.Reset(remaining)
		h.mu.Unlock()
		return
	}
	delete(h.sessions, id)
	h.mu.Unlock()
	entry.cancel()
	_ = entry.session.Close()
}
func (h *handles) expireJob(id string, entry *jobHandle) {
	h.mu.Lock()
	if h.jobs[id] != entry {
		h.mu.Unlock()
		return
	}
	if remaining := time.Until(entry.expires); remaining > 0 {
		entry.timer.Reset(remaining)
		h.mu.Unlock()
		return
	}
	delete(h.jobs, id)
	h.mu.Unlock()
	entry.cancel()
	entry.job.Cancel()
	_, _ = entry.job.Wait(context.Background())
}
