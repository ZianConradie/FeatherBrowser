package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

const crawlHelp = `Usage: featherbrowser crawl [options] URL
       featherbrowser crawl session [common options]

Options: --scope domain|subtree|unrestricted --order bfs|dfs|relevance
  --query TEXT --search-query TEXT --max-pages N --max-depth N --workers N
  --max-requests N --max-bytes N --max-output-chars N
  --max-duration DURATION --request-timeout DURATION --delay DURATION
  --retries N --engine http|chromium --executable PATH
  --no-sitemaps --private --progress
Common options include --json, --offline and --allow-private-network.
Session accepts JSON lines with op start, status, pause, resume, cancel,
wait or close. Start takes a request object and returns a session-local id.`

func crawlArgs(args []string) []string {
	values := map[string]bool{}
	for k, v := range extractValueFlags {
		values[k] = v
	}
	for _, k := range strings.Fields("scope order search-query max-pages max-depth workers max-requests max-bytes max-output-chars max-duration request-timeout delay retries") {
		values[k] = true
	}
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(strings.SplitN(a, "=", 2)[0], "-")
			if values[name] && !strings.Contains(a, "=") && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(append(flags, "--"), pos...)
}

func runCrawlCommand(args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	session := len(args) > 0 && args[0] == "session"
	if session {
		args = args[1:]
	}
	flags := &commonFlags{}
	var progress bool
	fs := flag.NewFlagSet("crawl", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerCommonFlags(fs, flags)
	fs.BoolVar(&progress, "progress", false, "write crawl progress to stderr")
	var r featherbrowser.CrawlRequest
	var searchQuery string
	var depth int
	var duration, timeout, delay time.Duration
	fs.StringVar(&r.Scope, "scope", "", "crawl scope")
	fs.StringVar(&r.Order, "order", "", "scheduling order")
	fs.StringVar(&r.Query, "query", "", "relevance query")
	fs.StringVar(&searchQuery, "search-query", "", "explicit provider search for seeds")
	fs.StringVar(&r.Engine, "engine", "", "http or chromium")
	fs.StringVar(&r.BrowserExecutable, "executable", "", "Chromium executable")
	fs.IntVar(&r.MaxPages, "max-pages", 0, "page limit")
	fs.IntVar(&depth, "max-depth", 0, "depth limit")
	fs.IntVar(&r.Workers, "workers", 0, "worker limit")
	fs.IntVar(&r.MaxRequests, "max-requests", 0, "request limit")
	fs.Int64Var(&r.MaxBytes, "max-bytes", 0, "byte limit")
	fs.IntVar(&r.MaxOutputChars, "max-output-chars", 0, "output character limit")
	fs.DurationVar(&duration, "max-duration", 0, "crawl duration")
	fs.DurationVar(&timeout, "request-timeout", 0, "request timeout")
	fs.DurationVar(&delay, "delay", 0, "per-origin delay")
	fs.IntVar(&r.Retries, "retries", 0, "retry limit")
	fs.BoolVar(&r.DisableSitemaps, "no-sitemaps", false, "disable sitemap discovery")
	fs.BoolVar(&r.Private, "private", false, "do not persist documents")
	if err := fs.Parse(crawlArgs(args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, crawlHelp)
			return exitOK
		}
		writeError(stderr, jsonRequested(args), featherbrowser.NewError("INVALID_ARGUMENT", err.Error(), false, err))
		return exitUsage
	}
	flags.visited = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { flags.visited[f.Name] = true })
	if session {
		for _, name := range strings.Fields("scope order query search-query engine executable max-pages max-depth workers max-requests max-bytes max-output-chars max-duration request-timeout delay retries no-sitemaps private") {
			if flags.visited[name] {
				writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "set crawl options in each start request", false, nil))
				return exitUsage
			}
		}
	}
	if session && fs.NArg() != 0 || !session && fs.NArg() != 1 {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", crawlHelp, false, nil))
		return exitUsage
	}
	if !session {
		r.URL = fs.Arg(0)
	}
	if searchQuery != "" {
		r.Search = &featherbrowser.SearchRequest{Query: searchQuery}
	}
	if flags.visited["max-depth"] {
		r.MaxDepth = &depth
	}
	if flags.visited["delay"] {
		d := featherbrowser.Duration(delay)
		r.Delay = &d
	}
	r.MaxDuration = featherbrowser.Duration(duration)
	r.RequestTimeout = featherbrowser.Duration(timeout)
	cfg, err := loadConfig(flags, lookupEnv)
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	client, err := featherbrowser.New(cfg)
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	defer client.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if session {
		return crawlSession(ctx, client, stdout, stderr)
	}
	var result featherbrowser.CrawlResponse
	if progress {
		if session {
			writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "--progress is for one-shot crawls", false, nil))
			return exitUsage
		}
		var job *featherbrowser.CrawlJob
		job, err = client.StartCrawl(ctx, r)
		if err == nil {
			defer job.Cancel()
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
		loop:
			for {
				select {
				case <-job.Done():
					result, err = job.Wait(context.Background())
					break loop
				case <-ctx.Done():
					job.Cancel()
					result, err = job.Wait(context.Background())
					break loop
				case <-ticker.C:
					snap := job.Snapshot()
					_ = json.NewEncoder(stderr).Encode(map[string]any{"progress": map[string]any{"state": snap.State, "attempted": snap.Attempted, "requests": snap.Requests, "bytes": snap.Bytes, "pending": snap.Pending, "in_flight": snap.InFlight}})
				}
			}
			if err == nil && result.State == "canceled" {
				err = featherbrowser.NewError("CANCELED", "crawl canceled", false, context.Canceled)
			}
			if err == nil && result.State == "limited" && result.Reason == "duration_limit" {
				err = featherbrowser.NewError("TIMEOUT", "crawl duration exceeded", true, context.DeadlineExceeded)
			}
		}
	} else {
		result, err = client.Crawl(ctx, r)
	}
	if flags.json && result.State != "" {
		_ = json.NewEncoder(stdout).Encode(result)
	} else if !flags.json {
		for _, p := range result.Index {
			fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", p.URL, p.DocumentID, p.Revision, strings.Join(strings.Fields(p.Title), " "))
		}
		for _, f := range result.Failures {
			fmt.Fprintf(stderr, "%s %s\n", f.Code, f.URL)
		}
		for _, w := range result.Warnings {
			fmt.Fprintln(stderr, w)
		}
		if result.Reason != "" && result.Reason != "frontier_empty" {
			fmt.Fprintln(stderr, result.Reason)
		}
	}
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	return exitOK
}

type crawlSessionCommand struct {
	Op      string                      `json:"op"`
	ID      int                         `json:"id,omitempty"`
	Request featherbrowser.CrawlRequest `json:"request,omitempty"`
}

func crawlSession(ctx context.Context, c *featherbrowser.Client, out, errout io.Writer) int {
	jobs := map[int]*featherbrowser.CrawlJob{}
	next := 0
	defer func() {
		for _, j := range jobs {
			j.Cancel()
		}
	}()
	stop := context.AfterFunc(ctx, func() {
		if c, ok := browserInput.(io.Closer); ok {
			_ = c.Close()
		}
	})
	defer stop()
	scan := bufio.NewScanner(browserInput)
	scan.Buffer(make([]byte, 4096), 1<<20)
	enc := json.NewEncoder(out)
	for scan.Scan() {
		var q crawlSessionCommand
		reply := map[string]any{}
		var err error
		dec := json.NewDecoder(bytes.NewReader(scan.Bytes()))
		dec.DisallowUnknownFields()
		err = dec.Decode(&q)
		if err == nil {
			var extra any
			if e := dec.Decode(&extra); e != io.EOF {
				err = errors.New("unexpected trailing JSON")
			}
		}
		if err != nil {
			err = featherbrowser.NewError("INVALID_ARGUMENT", "invalid crawl session command", false, err)
		} else if q.Op == "start" {
			if len(jobs) >= 100 {
				err = featherbrowser.NewError("CRAWL_LIMIT", "session job limit reached", false, nil)
			} else {
				var j *featherbrowser.CrawlJob
				j, err = c.StartCrawl(ctx, q.Request)
				if err == nil {
					next++
					jobs[next] = j
					reply["id"] = next
					reply["result"] = j.Snapshot()
				}
			}
		} else if q.Op == "close" {
			_ = enc.Encode(map[string]any{"closed": true})
			return exitOK
		} else if j := jobs[q.ID]; j != nil {
			switch q.Op {
			case "status":
				reply["result"] = j.Snapshot()
			case "pause":
				reply["changed"] = j.Pause()
				reply["result"] = j.Snapshot()
			case "resume":
				reply["changed"] = j.Resume()
				reply["result"] = j.Snapshot()
			case "cancel":
				j.Cancel()
				reply["result"] = j.Snapshot()
			case "wait":
				var r featherbrowser.CrawlResponse
				r, err = j.Wait(ctx)
				reply["result"] = r
				if err == nil {
					delete(jobs, q.ID)
				}
			default:
				err = featherbrowser.NewError("INVALID_ARGUMENT", "unknown operation", false, nil)
			}
			reply["id"] = q.ID
		} else {
			err = featherbrowser.NewError("INVALID_ARGUMENT", "unknown job", false, nil)
		}
		if err != nil {
			reply["error"] = classifyError(err)
		}
		if e := enc.Encode(reply); e != nil {
			return exitFailure
		}
	}
	if ctx.Err() != nil {
		return exitFailure
	}
	if err := scan.Err(); err != nil {
		fmt.Fprintln(errout, err)
		return exitFailure
	}
	return exitOK
}
