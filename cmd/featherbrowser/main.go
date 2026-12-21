package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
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

var stubCommands = map[string]bool{
	"search":  true,
	"extract": true,
	"browse":  true,
	"crawl":   true,
	"cache":   true,
	"session": true,
	"serve":   true,
	"mcp":     true,
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.LookupEnv))
}

func run(args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		writeHelp(stdout)
		return exitOK
	}
	command := args[0]
	switch command {
	case "-h", "--help", "help":
		writeHelp(stdout)
		return exitOK
	case "version":
		fmt.Fprintf(stdout, "featherbrowser %s\n", version)
		return exitOK
	case "config", "doctor":
		flags, parseErr := parseCommonFlags(command, args[1:], false)
		if parseErr != nil {
			writeError(stderr, jsonRequested(args[1:]), classifyError(parseErr))
			return exitUsage
		}
		if flags.help {
			writeHelp(stdout)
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
		if stubCommands[command] {
			flags, parseErr := parseCommonFlags(command, args[1:], true)
			if parseErr != nil {
				writeError(stderr, jsonRequested(args[1:]), classifyError(parseErr))
				return exitUsage
			}
			if flags.help {
				writeHelp(stdout)
				return exitOK
			}
			if _, err := loadConfig(flags, lookupEnv); err != nil {
				ferr := classifyError(err)
				writeError(stderr, flags.json, ferr)
				if ferr.Code == "INVALID_ARGUMENT" {
					return exitUsage
				}
				return exitFailure
			}
			writeError(stderr, flags.json, featherbrowser.NewError(
				"NOT_IMPLEMENTED",
				"the "+command+" capability is not implemented in Milestone 1 (Foundation)",
				false,
				featherbrowser.ErrNotImplemented,
			))
			return exitNotImplemented
		}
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
  config    Show effective configuration (default TOML; use --json for JSON)
  doctor    Diagnose foundation readiness and optional dependencies
  version   Show version
  search, extract, browse, crawl, cache, session, serve, mcp
            Interface skeletons; not implemented in Milestone 1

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
	logLevel        string
	visited         map[string]bool
}

func parseCommonFlags(command string, args []string, allowPositional bool) (*commonFlags, error) {
	flags := &commonFlags{}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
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
	fs.StringVar(&flags.logLevel, "log-level", "", "log level")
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
	if flags.visited["log-level"] {
		v := flags.logLevel
		opts.Overrides.LoggingLevel = &v
	}
	cfg, err := config.Load(opts)
	if err != nil {
		return config.Config{}, err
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
