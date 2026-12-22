package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

const (
	version = "0.1.0-dev"

	exitOK             = 0
	exitFailure        = 1
	exitUsage          = 2
	exitNotImplemented = 3
)

// searchClientFactory is replaced in tests to inject deterministic providers.
var searchClientFactory = func(cfg config.Config) (*featherbrowser.Client, error) {
	return featherbrowser.New(cfg)
}

// cliCacheDir resolves the default persistent search cache directory for CLI
// invocations when no cache.dir is configured. Tests replace it to stay isolated.
var cliCacheDir = func() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "featherbrowser", "search-cache"), nil
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.LookupEnv))
}

func run(args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runWithInput(args, os.Stdin, stdout, stderr, lookupEnv)
}

func runWithInput(args []string, input io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// Help is also available as JSON without mixing diagnostics into stdout.
	if len(args) > 1 && jsonRequested(args[1:]) {
		for _, arg := range args[1:] {
			if arg == "--" {
				break
			}
			if arg == "--help" || arg == "-h" {
				clean := make([]string, 0, len(args))
				for _, a := range args {
					if a != "--json" && a != "-json" && a != "--json=true" {
						clean = append(clean, a)
					}
				}
				var help bytes.Buffer
				code := runWithInput(clean, input, &help, stderr, lookupEnv)
				if code == 0 {
					_ = json.NewEncoder(stdout).Encode(map[string]string{"command": args[0], "help": help.String()})
				}
				return code
			}
		}
	}
	if len(args) == 0 {
		writeHelp(stdout)
		return exitOK
	}
	command := args[0]
	switch command {
	case "-h", "--help", "help":
		if command == "help" && len(args) > 1 && args[1] != "--json" {
			next := []string{args[1], "--help"}
			if jsonRequested(args[1:]) {
				next = append(next, "--json")
			}
			return runWithInput(next, input, stdout, stderr, lookupEnv)
		}
		if jsonRequested(args[1:]) {
			var buf bytes.Buffer
			writeHelp(&buf)
			_ = json.NewEncoder(stdout).Encode(map[string]string{"command": "help", "help": buf.String()})
		} else {
			writeHelp(stdout)
		}
		return exitOK
	case "version":
		if len(args) > 1 && (args[1] == "--help" || args[1] == "-h") {
			fmt.Fprintln(stdout, "Usage: featherbrowser version [--json]")
			return exitOK
		}
		if jsonRequested(args[1:]) {
			_ = json.NewEncoder(stdout).Encode(map[string]string{"version": version})
			return exitOK
		}
		fmt.Fprintf(stdout, "featherbrowser %s\n", version)
		return exitOK
	case "serve", "mcp", "batch":
		return runInterfaceCommand(command, args[1:], input, stdout, stderr, lookupEnv)
	case "search":
		return runSearchCommand(args[1:], stdout, stderr, lookupEnv)
	case "cache":
		return runCacheCommand(args[1:], stdout, stderr, lookupEnv)
	case "extract":
		return runExtractCommand(args[1:], stdout, stderr, lookupEnv)
	case "crawl":
		return runCrawlCommand(args[1:], stdout, stderr, lookupEnv)
	case "browse", "session":
		return runBrowserCommand(command, args[1:], stdout, stderr, lookupEnv)
	case "config", "doctor":
		flags, parseErr := parseCommonFlags(command, args[1:], false)
		if parseErr != nil {
			writeError(stderr, jsonRequested(args[1:]), classifyError(parseErr))
			return exitUsage
		}
		if flags.help {
			fmt.Fprintf(stdout, "Usage: featherbrowser %s [--json] [common options]\n", command)
			if command == "config" {
				fmt.Fprintln(stdout, "Show effective configuration and precedence.")
			} else {
				fmt.Fprintln(stdout, "Report local capabilities and configuration readiness.")
			}
			return exitOK
		}
		cfg, err := loadConfig(flags, lookupEnv)
		if err != nil {
			ferr := classifyError(err)
			writeError(stderr, flags.json, ferr)
			if ferr.Code == "INVALID_ARGUMENT" {
				return exitUsage
			}
			return exitFailure
		}
		if command == "config" {
			return runConfig(stdout, stderr, flags, cfg)
		}
		return runDoctor(stdout, stderr, flags, cfg)
	default:
		writeError(stderr, false, featherbrowser.NewError(
			"UNKNOWN_COMMAND",
			fmt.Sprintf("unknown command %q", command),
			false,
			nil,
		))
		writeHelp(stderr)
		return exitUsage
	}
}

func writeHelp(w io.Writer) {
	fmt.Fprintf(w, `FeatherBrowser %s
A lightweight, local-first web toolkit built for AI agents.

Usage:
  featherbrowser <command> [options]

Commands:
  search    Search using adaptive metasearch providers
  extract   Fetch and extract structured content from a URL
  browse    Navigate a page with the HTTP or optional Chromium engine
  session   Run an isolated browser session over JSON lines
  crawl     Crawl scoped pages or run a JSON-lines crawl session
  cache     Inspect, search and clear local storage
  config    Show effective configuration (default TOML; use --json for JSON)
  doctor    Diagnose foundation readiness and optional dependencies
  version   Show version
  serve     Run the local HTTP API
  mcp       Run the MCP stdio server
  batch     Execute a bounded JSON batch from stdin

Common options:
  --config PATH                    Configuration file (TOML)
  --json                           Machine-readable JSON output
  --offline                        Prohibit all external network requests
  --allow-private-network          Explicitly allow trusted local/private destinations
  --timeout DURATION               Per-request timeout (e.g. 30s)
  --max-response-bytes N           Maximum downloaded response bytes
  --max-decompressed-bytes N       Maximum decompressed response bytes
  --max-redirects N                Maximum redirects to follow
  --max-concurrent N               Maximum concurrent network requests
  --tls-ca-file PATH               Additional trusted TLS CA certificates (PEM)
  --cache-dir PATH                 Search cache directory (CLI default: user cache dir)
  --log-level LEVEL                off, error, warn, info, debug or trace
  -h, --help                       Show this help
`, version)
}

type commonFlags struct {
	json            bool
	help            bool
	configFile      string
	offline         bool
	allowPrivate    bool
	timeout         string
	maxResponse     int64
	maxDecompressed int64
	maxRedirects    int
	maxConcurrent   int
	tlsCAFile       string
	cacheDir        string
	logLevel        string
	visited         map[string]bool

	mode          string
	providers     string
	category      string
	depth         string
	searchResults int
	forceRefresh  bool
	attribution   bool
	positional    []string

	format            string
	query             string
	maxChars          int
	page              int
	sections          stringListFlag
	includeComments   bool
	includeNavigation bool
	diagnostics       bool
	private           bool
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }

func (s *stringListFlag) Set(value string) error {
	value = strings.TrimSpace(value)
	if value != "" {
		*s = append(*s, value)
	}
	return nil
}

func registerCommonFlags(fs *flag.FlagSet, flags *commonFlags) {
	fs.BoolVar(&flags.json, "json", false, "machine-readable JSON output")
	fs.StringVar(&flags.configFile, "config", "", "configuration file path")
	fs.BoolVar(&flags.offline, "offline", false, "prohibit all external network requests")
	fs.BoolVar(&flags.allowPrivate, "allow-private-network", false, "allow private network destinations")
	fs.StringVar(&flags.timeout, "timeout", "", "per-request timeout")
	fs.Int64Var(&flags.maxResponse, "max-response-bytes", 0, "maximum response bytes")
	fs.Int64Var(&flags.maxDecompressed, "max-decompressed-bytes", 0, "maximum decompressed response bytes")
	fs.IntVar(&flags.maxRedirects, "max-redirects", 0, "maximum redirects")
	fs.IntVar(&flags.maxConcurrent, "max-concurrent", 0, "maximum concurrent requests")
	fs.StringVar(&flags.tlsCAFile, "tls-ca-file", "", "additional trusted TLS CA file")
	fs.StringVar(&flags.cacheDir, "cache-dir", "", "search cache directory")
	fs.StringVar(&flags.logLevel, "log-level", "", "log level")
}

func parseCommonFlags(command string, args []string, allowPositional bool) (*commonFlags, error) {
	flags := &commonFlags{}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerCommonFlags(fs, flags)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return &commonFlags{help: true}, nil
		}
		return nil, featherbrowser.NewError("INVALID_ARGUMENT", err.Error(), false, err)
	}
	if !allowPositional && fs.NArg() != 0 {
		return nil, featherbrowser.NewError("INVALID_ARGUMENT", "unexpected positional arguments", false, nil)
	}
	flags.visited = make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { flags.visited[f.Name] = true })
	return flags, nil
}

var searchValueFlags = map[string]bool{
	"config": true, "timeout": true, "max-response-bytes": true,
	"max-decompressed-bytes": true, "max-redirects": true, "max-concurrent": true,
	"tls-ca-file": true, "cache-dir": true, "log-level": true, "mode": true, "providers": true,
	"category": true, "depth": true, "max-results": true, "limit": true,
}

// reorderSearchArgs allows flags before or after the positional query while
// leaving post-"--" tokens untouched. Go's flag package otherwise stops at the
// first positional argument.
func reorderSearchArgs(args []string) []string {
	flagArgs := make([]string, 0, len(args))
	positional := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			name := strings.TrimLeft(arg, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				name = name[:eq]
			}
			flagArgs = append(flagArgs, arg)
			if searchValueFlags[name] && !strings.Contains(arg, "=") && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		positional = append(positional, arg)
	}
	ordered := make([]string, 0, len(flagArgs)+len(positional)+1)
	ordered = append(ordered, flagArgs...)
	ordered = append(ordered, "--")
	ordered = append(ordered, positional...)
	return ordered
}

func parseSearchFlags(args []string) (*commonFlags, error) {
	flags := &commonFlags{}
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerCommonFlags(fs, flags)
	fs.StringVar(&flags.mode, "mode", "", "provider selection mode: auto, selected or all")
	fs.StringVar(&flags.providers, "providers", "", "comma-separated provider names for selected mode")
	fs.StringVar(&flags.category, "category", "", "search category")
	fs.StringVar(&flags.depth, "depth", "", "search depth: quick, standard or deep")
	fs.IntVar(&flags.searchResults, "max-results", 0, "maximum results to return")
	fs.BoolVar(&flags.forceRefresh, "force-refresh", false, "bypass cached results")
	fs.BoolVar(&flags.attribution, "attribution", false, "include provider attribution in plain output")
	if err := fs.Parse(reorderSearchArgs(args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return &commonFlags{help: true}, nil
		}
		return nil, featherbrowser.NewError("INVALID_ARGUMENT", err.Error(), false, err)
	}
	flags.positional = append([]string(nil), fs.Args()...)
	flags.visited = make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { flags.visited[f.Name] = true })
	return flags, nil
}

var extractValueFlags = map[string]bool{
	"config": true, "timeout": true, "max-response-bytes": true,
	"max-decompressed-bytes": true, "max-redirects": true, "max-concurrent": true,
	"tls-ca-file": true, "cache-dir": true, "log-level": true, "format": true,
	"mode": true, "query": true, "max-chars": true, "page": true, "section": true,
	"engine": true, "executable": true, "profile-dir": true, "resources": true,
	"actions": true, "idle-timeout": true,
}

// reorderExtractArgs allows flags before or after the positional URL while
// leaving post-"--" tokens untouched.
func reorderExtractArgs(args []string) []string {
	flagArgs := make([]string, 0, len(args))
	positional := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			name := strings.TrimLeft(arg, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				name = name[:eq]
			}
			flagArgs = append(flagArgs, arg)
			if extractValueFlags[name] && !strings.Contains(arg, "=") && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		positional = append(positional, arg)
	}
	ordered := make([]string, 0, len(flagArgs)+len(positional)+1)
	ordered = append(ordered, flagArgs...)
	ordered = append(ordered, "--")
	ordered = append(ordered, positional...)
	return ordered
}

func parseExtractFlags(args []string) (*commonFlags, error) {
	flags := &commonFlags{}
	fs := flag.NewFlagSet("extract", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerCommonFlags(fs, flags)
	fs.StringVar(&flags.format, "format", "", "output format: markdown, plain, json or html")
	fs.StringVar(&flags.mode, "mode", "", "extraction mode: raw, full, main or focused")
	fs.StringVar(&flags.query, "query", "", "query for deterministic focused extraction")
	fs.IntVar(&flags.maxChars, "max-chars", 0, "maximum content characters (Unicode code points)")
	fs.IntVar(&flags.page, "page", 0, "character-bounded page number (1-based; 0 = optimized single response)")
	fs.Var(&flags.sections, "section", "section ID to retrieve (repeatable)")
	fs.BoolVar(&flags.includeComments, "include-comments", false, "include comments sections")
	fs.BoolVar(&flags.includeNavigation, "include-navigation", false, "include navigation elements when present")
	fs.BoolVar(&flags.diagnostics, "diagnostics", false, "include optional diagnostics")
	fs.BoolVar(&flags.private, "private", false, "keep extraction in client-local memory")
	if err := fs.Parse(reorderExtractArgs(args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return &commonFlags{help: true}, nil
		}
		return nil, featherbrowser.NewError("INVALID_ARGUMENT", err.Error(), false, err)
	}
	flags.positional = append([]string(nil), fs.Args()...)
	flags.visited = make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { flags.visited[f.Name] = true })
	return flags, nil
}

func runExtractCommand(args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	flags, parseErr := parseExtractFlags(args)
	if parseErr != nil {
		writeError(stderr, jsonRequested(args), classifyError(parseErr))
		return exitUsage
	}
	if flags.help {
		writeExtractHelp(stdout)
		return exitOK
	}
	if len(flags.positional) != 1 {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "extract requires exactly one URL", false, nil))
		return exitUsage
	}
	if flags.visited["max-chars"] && flags.maxChars <= 0 {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "--max-chars must be positive", false, nil))
		return exitUsage
	}
	if flags.visited["page"] && flags.page < 1 {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "--page must be 1 or greater", false, nil))
		return exitUsage
	}
	cfg, err := loadConfig(flags, lookupEnv)
	if err != nil {
		ferr := classifyError(err)
		writeError(stderr, flags.json, ferr)
		if ferr.Code == "INVALID_ARGUMENT" {
			return exitUsage
		}
		return exitFailure
	}
	client, err := featherbrowser.New(cfg)
	if err != nil {
		ferr := classifyError(err)
		writeError(stderr, flags.json, ferr)
		if ferr.Code == "INVALID_ARGUMENT" {
			return exitUsage
		}
		return exitFailure
	}
	defer client.Close()

	request := featherbrowser.ExtractRequest{
		URL:               flags.positional[0],
		Private:           flags.private,
		IncludeComments:   flags.includeComments,
		IncludeNavigation: flags.includeNavigation,
		Diagnostics:       flags.diagnostics,
	}
	if flags.visited["format"] {
		request.Format = strings.TrimSpace(flags.format)
	}
	if flags.visited["mode"] {
		request.Mode = strings.TrimSpace(flags.mode)
	}
	if flags.visited["query"] {
		request.Query = flags.query
	}
	if flags.visited["max-chars"] {
		request.MaxChars = flags.maxChars
	}
	if flags.visited["page"] {
		request.Page = flags.page
	}
	if len(flags.sections) > 0 {
		request.Sections = append([]string(nil), flags.sections...)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	response, err := client.Extract(ctx, request)
	if err != nil {
		ferr := classifyError(err)
		writeError(stderr, flags.json, ferr)
		if ferr.Code == "INVALID_ARGUMENT" {
			return exitUsage
		}
		return exitFailure
	}
	if flags.json {
		data, marshalErr := json.MarshalIndent(response, "", "  ")
		if marshalErr != nil {
			writeError(stderr, true, featherbrowser.NewError("SERIALIZATION_ERROR", marshalErr.Error(), false, marshalErr))
			return exitFailure
		}
		fmt.Fprintln(stdout, string(data))
		return exitOK
	}
	content := response.Content
	fmt.Fprint(stdout, content)
	if content == "" || !strings.HasSuffix(content, "\n") {
		fmt.Fprintln(stdout)
	}
	if flags.diagnostics && response.Diagnostics != nil {
		if data, marshalErr := json.Marshal(response.Diagnostics); marshalErr == nil {
			fmt.Fprintln(stderr, string(data))
		}
	}
	return exitOK
}

func writeExtractHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  featherbrowser extract [options] <url>

Fetch a URL and extract structured content using a deterministic staged
pipeline (fetch, parse, clean, extract, normalize, optimize, render).
Supported inputs: HTML, plain text, Markdown, JSON, XML, PDF, CSV, DOCX and
PPTX. Output content never exceeds --max-chars Unicode code points.

Extract options:
  --format markdown|plain|json|html   Output format (default from config: markdown)
  --mode raw|full|main|focused        Extraction mode (default main; focused when --query is set)
  --query TEXT                        Deterministic focus query (no query rewriting)
  --max-chars N                       Maximum content characters (Unicode code points)
  --page N                            Character-bounded page number (1-based)
  --section ID                        Retrieve a specific section ID (repeatable)
  --include-comments                  Include comments sections
  --include-navigation                Include navigation sections
  --private                           Keep results in client-local memory
  --diagnostics                       Include optional diagnostics (stderr in plain output)
  --json                              Machine-readable JSON response envelope
  --offline                           Prohibit all external network requests
  --allow-private-network             Explicitly allow trusted local/private destinations
  --config PATH                       Configuration file (TOML)
  --timeout DURATION                  Per-request timeout (e.g. 30s)
  -h, --help                          Show this help
`)
}

func jsonRequested(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		name, value, hasValue := strings.Cut(arg, "=")
		if name != "--json" && name != "-json" {
			continue
		}
		if !hasValue {
			return true
		}
		enabled, err := strconv.ParseBool(value)
		return err == nil && enabled
	}
	return false
}

func loadConfig(flags *commonFlags, lookupEnv func(string) (string, bool)) (config.Config, error) {
	opts := config.LoadOptions{
		ConfigFile: flags.configFile,
		Getenv:     lookupEnv,
	}
	if flags.visited["timeout"] {
		d, err := time.ParseDuration(strings.TrimSpace(flags.timeout))
		if err != nil {
			return config.Config{}, featherbrowser.NewError("INVALID_ARGUMENT", "invalid --timeout: "+err.Error(), false, err)
		}
		opts.Overrides.NetworkTimeout = &d
	}
	if flags.visited["offline"] {
		v := flags.offline
		opts.Overrides.Offline = &v
	}
	if flags.visited["allow-private-network"] {
		v := flags.allowPrivate
		opts.Overrides.AllowPrivateNetwork = &v
	}
	if flags.visited["max-response-bytes"] {
		v := flags.maxResponse
		opts.Overrides.NetworkMaxResponseBytes = &v
	}
	if flags.visited["max-decompressed-bytes"] {
		v := flags.maxDecompressed
		opts.Overrides.NetworkMaxDecompressedBytes = &v
	}
	if flags.visited["max-redirects"] {
		v := flags.maxRedirects
		opts.Overrides.NetworkMaxRedirects = &v
	}
	if flags.visited["max-concurrent"] {
		v := flags.maxConcurrent
		opts.Overrides.NetworkMaxConcurrent = &v
	}
	if flags.visited["tls-ca-file"] {
		v := flags.tlsCAFile
		opts.Overrides.TLSCAFile = &v
	}
	if flags.visited["cache-dir"] {
		v := flags.cacheDir
		opts.Overrides.CacheDir = &v
	}
	if flags.visited["log-level"] {
		v := flags.logLevel
		opts.Overrides.LoggingLevel = &v
	}
	cfg, err := config.Load(opts)
	if err != nil {
		return config.Config{}, err
	}
	if cfg.Cache.Dir == "" {
		if dir, dirErr := cliCacheDir(); dirErr == nil {
			cfg.Cache.Dir = dir
		}
	}
	return cfg, nil
}

func runConfig(stdout, stderr io.Writer, flags *commonFlags, cfg config.Config) int {
	if flags.json {
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			writeError(stderr, true, featherbrowser.NewError("SERIALIZATION_ERROR", err.Error(), false, err))
			return exitFailure
		}
		fmt.Fprintln(stdout, string(data))
		return exitOK
	}
	encoder := toml.NewEncoder(stdout)
	if err := encoder.Encode(cfg); err != nil {
		writeError(stderr, false, featherbrowser.NewError("SERIALIZATION_ERROR", err.Error(), false, err))
		return exitFailure
	}
	return exitOK
}

func runDoctor(stdout, stderr io.Writer, flags *commonFlags, cfg config.Config) int {
	client, err := featherbrowser.New(cfg)
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	defer client.Close()
	report, err := client.Doctor(context.Background())
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	if flags.json {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			writeError(stderr, true, featherbrowser.NewError("SERIALIZATION_ERROR", err.Error(), false, err))
			return exitFailure
		}
		fmt.Fprintln(stdout, string(data))
		return exitOK
	}
	fmt.Fprintf(stdout, "Foundation ready: %t\n", report.FoundationReady)
	for _, check := range report.Checks {
		if check.Detail != "" {
			fmt.Fprintf(stdout, "%-28s %-16s %s\n", check.Name, check.Status, check.Detail)
		} else {
			fmt.Fprintf(stdout, "%-28s %s\n", check.Name, check.Status)
		}
	}
	return exitOK
}

func runSearchCommand(args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	flags, parseErr := parseSearchFlags(args)
	if parseErr != nil {
		writeError(stderr, jsonRequested(args), classifyError(parseErr))
		return exitUsage
	}
	if flags.help {
		writeSearchHelp(stdout)
		return exitOK
	}
	if len(flags.positional) == 0 {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "search requires a query", false, nil))
		return exitUsage
	}
	query := flags.positional[0]
	if len(flags.positional) > 1 {
		query = strings.Join(flags.positional, " ")
	}
	if flags.visited["max-results"] && flags.searchResults < 1 {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "--max-results must be positive", false, nil))
		return exitUsage
	}
	cfg, err := loadConfig(flags, lookupEnv)
	if err != nil {
		ferr := classifyError(err)
		writeError(stderr, flags.json, ferr)
		if ferr.Code == "INVALID_ARGUMENT" {
			return exitUsage
		}
		return exitFailure
	}
	request := featherbrowser.SearchRequest{Query: query}
	if flags.visited["mode"] {
		request.Mode = strings.TrimSpace(flags.mode)
	}
	if flags.visited["category"] {
		request.Category = strings.TrimSpace(flags.category)
	}
	if flags.visited["depth"] {
		request.Depth = strings.TrimSpace(flags.depth)
	}
	if flags.visited["max-results"] {
		request.MaxResults = flags.searchResults
	}
	if flags.visited["providers"] {
		request.Providers = splitCommaList(flags.providers)
		if !flags.visited["mode"] {
			request.Mode = config.SearchModeSelected
		}
	}
	request.ForceRefresh = flags.forceRefresh

	client, err := searchClientFactory(cfg)
	if err != nil {
		ferr := classifyError(err)
		writeError(stderr, flags.json, ferr)
		if ferr.Code == "INVALID_ARGUMENT" {
			return exitUsage
		}
		return exitFailure
	}
	defer client.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	response, err := client.Search(ctx, request)
	if err != nil {
		ferr := classifyError(err)
		writeError(stderr, flags.json, ferr)
		if ferr.Code == "INVALID_ARGUMENT" {
			return exitUsage
		}
		return exitFailure
	}
	if flags.json {
		data, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			writeError(stderr, true, featherbrowser.NewError("SERIALIZATION_ERROR", err.Error(), false, err))
			return exitFailure
		}
		fmt.Fprintln(stdout, string(data))
		return exitOK
	}
	writeCompactResults(stdout, response, flags.attribution)
	if response.Partial {
		for _, status := range response.Providers {
			if status.Status == "error" {
				fmt.Fprintf(stderr, "warning: provider %s failed: %s\n", status.Provider, status.Code)
			}
		}
	}
	return exitOK
}

func splitCommaList(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			result = append(result, part)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func writeCompactResults(w io.Writer, response featherbrowser.SearchResponse, attribution bool) {
	for index, result := range response.Results {
		fmt.Fprintf(w, "[%d] %s\n%s\n", result.Rank, result.Title, result.URL)
		if result.Description != "" {
			fmt.Fprintln(w, result.Description)
		}
		if attribution {
			providers := result.Providers
			if len(providers) == 0 && result.Provider != "" {
				providers = []string{result.Provider}
			}
			if len(providers) > 0 {
				fmt.Fprintf(w, "Source: %s\n", strings.Join(providers, ", "))
			}
		}
		if index < len(response.Results)-1 {
			fmt.Fprintln(w)
		}
	}
}

func writeSearchHelp(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  featherbrowser search [options] <query>

Search using adaptive metasearch providers. The supplied query is sent to
providers unchanged and is never rewritten or expanded.

Search options:
  --mode auto|selected|all          Provider selection mode (default auto)
  --providers NAME1,NAME2           Comma-separated providers for selected mode
  --category CATEGORY               general, news, code, repositories, docs,
                                    documentation, academic, images or video
  --depth quick|standard|deep       Search depth preset (default standard)
  --max-results N                   Maximum results (1-%d)
  --force-refresh                   Bypass cached results
  --attribution                     Include provider attribution in plain output
  --json                            Machine-readable structured output
  --offline                         Prohibit all external network requests
  --allow-private-network           Explicitly allow trusted local/private destinations
  --config PATH                     Configuration file (TOML)
  --cache-dir PATH                  Search cache directory
  --timeout DURATION                Per-request timeout (e.g. 30s)
  -h, --help                        Show this help
`, config.MaxSearchResults)
}

func classifyError(err error) *featherbrowser.Error {
	var ferr *featherbrowser.Error
	if errors.As(err, &ferr) {
		return ferr
	}
	code := "INTERNAL_ERROR"
	switch {
	case errors.Is(err, config.ErrConfigRead):
		code = "CONFIG_READ_ERROR"
	case errors.Is(err, config.ErrConfigTooLarge),
		errors.Is(err, config.ErrUnknownConfig),
		errors.Is(err, config.ErrInvalidConfig):
		code = "INVALID_CONFIG"
	}
	return featherbrowser.NewError(code, err.Error(), false, err)
}

func writeError(w io.Writer, asJSON bool, err *featherbrowser.Error) {
	if err == nil {
		return
	}
	if asJSON {
		data, marshalErr := json.Marshal(err)
		if marshalErr == nil {
			fmt.Fprintln(w, string(data))
			return
		}
	}
	fmt.Fprintf(w, "error: %s: %s\n", err.Code, err.Message)
}
