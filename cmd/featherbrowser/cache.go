package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

func runCacheCommand(args []string, stdout, stderr io.Writer, env func(string) (string, bool)) int {
	usage := func() {
		fmt.Fprintln(stdout, "Usage: featherbrowser cache stats|clear|search|recall|revisions|diff [options] [arguments]\n  clear [--expired]     Remove stored records\n  search <query>        Search indexed documents\n  recall <id> [revision]\n  revisions <id>\n  diff <id> <from> <to>\n  --limit N             Maximum search matches (1–100)\n  --cache-dir PATH      Storage directory\n  --json                JSON output")
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		usage()
		return exitOK
	}
	op := args[0]
	fs := flag.NewFlagSet("cache", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	flags := &commonFlags{}
	registerCommonFlags(fs, flags)
	limit := fs.Int("limit", 10, "maximum results")
	expired := fs.Bool("expired", false, "clear expired entries only")
	if err := fs.Parse(reorderSearchArgs(args[1:])); err != nil {
		if err == flag.ErrHelp {
			usage()
			return exitOK
		}
		writeError(stderr, jsonRequested(args), featherbrowser.NewError("INVALID_ARGUMENT", err.Error(), false, err))
		return exitUsage
	}
	flags.visited = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { flags.visited[f.Name] = true })
	a := fs.Args()
	valid := false
	switch op {
	case "stats":
		valid = len(a) == 0
	case "clear":
		valid = len(a) == 0
	case "search", "revisions":
		valid = len(a) == 1
	case "recall":
		valid = len(a) == 1 || len(a) == 2
	case "diff":
		valid = len(a) == 3
	}
	if !valid || *limit < 1 || *limit > 100 || (*expired && op != "clear") {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "invalid cache operation or arguments", false, nil))
		return exitUsage
	}
	cfg, err := loadConfig(flags, env)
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
	ctx := context.Background()
	var result any
	switch op {
	case "stats":
		result, err = client.CacheStats(ctx)
	case "clear":
		err = client.ClearCache(ctx, *expired)
		result = map[string]bool{"cleared": err == nil}
	case "search":
		result, err = client.LocalSearch(ctx, a[0], *limit)
	case "recall":
		rev := ""
		if len(a) > 1 {
			rev = a[1]
		}
		result, err = client.Recall(ctx, a[0], rev)
	case "revisions":
		result, err = client.Revisions(ctx, a[0])
	case "diff":
		result, err = client.DiffDocuments(ctx, a[0], a[1], a[2])
	}
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	if !flags.json {
		switch v := result.(type) {
		case featherbrowser.CacheStats:
			fmt.Fprintf(stdout, "entries=%d bytes=%d\n", v.Entries, v.Bytes)
		case []featherbrowser.LocalMatch:
			for _, m := range v {
				fmt.Fprintf(stdout, "%s %s %s\n%s\n", m.DocumentID, m.Revision, m.URL, m.Excerpt)
			}
		case featherbrowser.StoredDocument:
			fmt.Fprintf(stdout, "%s %s %s\n%s\n", v.DocumentID, v.Revision, v.URL, v.Text)
		case []string:
			for _, rev := range v {
				fmt.Fprintln(stdout, rev)
			}
		case featherbrowser.DocumentDiff:
			fmt.Fprintln(stdout, "start_line="+strconv.Itoa(v.StartLine))
			for _, line := range v.Removed {
				fmt.Fprintln(stdout, "- "+line)
			}
			for _, line := range v.Added {
				fmt.Fprintln(stdout, "+ "+line)
			}
		case map[string]bool:
			fmt.Fprintln(stdout, "cleared="+strconv.FormatBool(v["cleared"]))
		}
		return exitOK
	}
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if err = enc.Encode(result); err != nil {
		writeError(stderr, flags.json, featherbrowser.NewError("SERIALIZATION_ERROR", strings.TrimSpace(err.Error()), false, err))
		return exitFailure
	}
	return exitOK
}
