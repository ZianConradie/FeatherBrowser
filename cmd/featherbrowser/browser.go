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

var browserInput io.Reader = os.Stdin

type sessionCommand struct {
	Op         string                        `json:"op"`
	Tab        string                        `json:"tab,omitempty"`
	URL        string                        `json:"url,omitempty"`
	Previous   string                        `json:"previous,omitempty"`
	Action     featherbrowser.BrowserAction  `json:"action,omitempty"`
	Extract    featherbrowser.ExtractRequest `json:"extract,omitempty"`
	Dir        string                        `json:"dir,omitempty"`
	Name       string                        `json:"name,omitempty"`
	Authorized bool                          `json:"authorized,omitempty"`
}

func runBrowserCommand(command string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	flags := &commonFlags{}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerCommonFlags(fs, flags)
	var engine, exe, profile, resources, actions, idle string
	var headed, private bool
	fs.StringVar(&engine, "engine", "", "auto, http or chromium")
	fs.StringVar(&exe, "executable", "", "Chromium executable path")
	fs.StringVar(&profile, "profile-dir", "", "dedicated persistent Chromium profile directory")
	fs.StringVar(&resources, "resources", "", "comma-separated image,media,font")
	fs.StringVar(&actions, "actions", "", "JSON array of authorized browser actions")
	fs.StringVar(&idle, "idle-timeout", "", "session idle timeout")
	fs.BoolVar(&headed, "headed", false, "show Chromium window")
	fs.BoolVar(&private, "private", false, "keep HTTP cache in client-local memory")
	if err := fs.Parse(reorderExtractArgs(args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, browserHelp)
			return exitOK
		}
		writeError(stderr, jsonRequested(args), featherbrowser.NewError("INVALID_ARGUMENT", err.Error(), false, err))
		return exitUsage
	}
	flags.visited = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { flags.visited[f.Name] = true })
	if command == "browse" && fs.NArg() != 1 || command == "session" && fs.NArg() != 0 {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", command+" expects "+map[bool]string{true: "one URL", false: "no positional arguments"}[command == "browse"], false, nil))
		return exitUsage
	}
	opts := featherbrowser.BrowserOptions{Engine: engine, Executable: exe, ProfileDir: profile, Headed: headed, Private: private}
	if resources != "" {
		opts.Resources = strings.Split(resources, ",")
	}
	if idle != "" {
		d, err := time.ParseDuration(idle)
		if err != nil {
			writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "invalid idle timeout", false, err))
			return exitUsage
		}
		opts.IdleTimeout = d
	}
	var acts []featherbrowser.BrowserAction
	if actions != "" {
		if err := json.Unmarshal([]byte(actions), &acts); err != nil || len(acts) > 100 {
			writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "invalid actions JSON", false, err))
			return exitUsage
		}
	}
	if command == "session" && len(acts) > 0 {
		writeError(stderr, flags.json, featherbrowser.NewError("INVALID_ARGUMENT", "use JSON lines for session actions", false, nil))
		return exitUsage
	}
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
	s, err := client.OpenBrowser(ctx, opts)
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	defer s.Close()
	if command == "session" {
		return browserLines(ctx, s, browserInput, stdout, stderr)
	}
	page, err := s.Navigate(ctx, "", fs.Arg(0))
	if err == nil {
		for _, a := range acts {
			page, err = s.Act(ctx, "", a)
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		writeError(stderr, flags.json, classifyError(err))
		return exitFailure
	}
	if flags.json {
		_ = json.NewEncoder(stdout).Encode(page)
	} else {
		fmt.Fprintf(stdout, "%s\n%s\n%s\n", page.URL, page.Title, page.Text)
		for _, e := range page.Elements {
			fmt.Fprintf(stdout, "%s %s %s\n", e.ID, e.Role, e.Name)
		}
	}
	return exitOK
}

const browserHelp = `browse URL [options] or session [options]
  --engine auto|http|chromium   HTTP is the automatic default
  --executable PATH            Chromium executable
  --profile-dir PATH           Dedicated persistent profile (opt-in)
  --headed                     Show browser window
  --resources image,media,font  Restore blocked resource types
  --private                    Use client-local HTTP cache
  --idle-timeout DURATION      Session idle shutdown
  --actions JSON               Browse action array
  --json                       JSON snapshot output
  session reads one JSON command per line and writes one JSON result per line.
  Common network and configuration flags also apply.`

func browserLines(ctx context.Context, s *featherbrowser.BrowserSession, input io.Reader, out, errOut io.Writer) int {
	// Interrupt a blocking stdin read when the session is canceled.
	stop := context.AfterFunc(ctx, func() {
		if closer, ok := input.(io.Closer); ok {
			_ = closer.Close()
		}
	})
	defer stop()
	scan := bufio.NewScanner(input)
	scan.Buffer(make([]byte, 4096), 1<<20)
	enc := json.NewEncoder(out)
	for scan.Scan() {
		if ctx.Err() != nil {
			return exitFailure
		}
		var cmd sessionCommand
		dec := json.NewDecoder(bytes.NewReader(scan.Bytes()))
		dec.DisallowUnknownFields()
		err := dec.Decode(&cmd)
		if err == nil {
			var extra any
			if trailing := dec.Decode(&extra); trailing != io.EOF {
				err = errors.New("unexpected trailing JSON")
			}
		}
		var result any
		if err == nil {
			switch cmd.Op {
			case "navigate":
				result, err = s.Navigate(ctx, cmd.Tab, cmd.URL)
			case "read":
				result, err = s.Read(ctx, cmd.Tab, cmd.Previous)
			case "act":
				result, err = s.Act(ctx, cmd.Tab, cmd.Action)
			case "new_tab":
				result, err = s.NewTab(ctx)
			case "close_tab":
				err = s.CloseTab(ctx, cmd.Tab)
				result = true
			case "accessibility":
				result, err = s.Accessibility(ctx, cmd.Tab)
			case "screenshot":
				result, err = s.Screenshot(ctx, cmd.Tab)
			case "extract":
				result, err = s.Extract(ctx, cmd.Tab, cmd.Extract)
			case "download":
				err = s.Download(ctx, cmd.URL, cmd.Dir, cmd.Name, cmd.Authorized)
				result = true
			case "close":
				_ = enc.Encode(map[string]any{"result": true})
				return exitOK
			default:
				err = featherbrowser.NewError("INVALID_ARGUMENT", "unknown session operation", false, nil)
			}
		} else {
			err = featherbrowser.NewError("INVALID_ARGUMENT", "invalid session command", false, err)
		}
		if err != nil {
			if e := enc.Encode(map[string]any{"error": classifyError(err)}); e != nil {
				return exitFailure
			}
		} else {
			if e := enc.Encode(map[string]any{"result": result}); e != nil {
				return exitFailure
			}
		}
	}
	if ctx.Err() != nil {
		return exitFailure
	}
	if err := scan.Err(); err != nil {
		writeError(errOut, true, featherbrowser.NewError("INVALID_ARGUMENT", "session input exceeds limit or failed", false, err))
		return exitFailure
	}
	return exitOK
}
