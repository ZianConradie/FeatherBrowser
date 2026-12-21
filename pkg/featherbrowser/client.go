// Package featherbrowser is FeatherBrowser's public Go library. It provides a
// typed, context-aware client that wraps the same core used by the CLI and
// future interfaces. Capability methods are skeletons in Milestone 1 and
// return a structured NOT_IMPLEMENTED error until their milestones begin.
package featherbrowser

import (
	"context"
	"errors"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/network"
)

// Config is FeatherBrowser's shared configuration model.
type Config = config.Config

// Duration is the human-readable duration type used by Config fields (for
// example "30s" or "24h" in TOML and JSON).
type Duration = config.Duration

// Nested configuration section types.
type (
	SearchConfig   = config.SearchConfig
	ExtractConfig  = config.ExtractConfig
	CacheConfig    = config.CacheConfig
	BrowserConfig  = config.BrowserConfig
	NetworkConfig  = config.NetworkConfig
	SecurityConfig = config.SecurityConfig
	LoggingConfig  = config.LoggingConfig
)

// LoadOptions controls configuration loading. Precedence is
// request/CLI > environment > configuration file > built-in defaults.
type LoadOptions = config.LoadOptions

// Overrides contains request/CLI-level configuration values.
type Overrides = config.Overrides

// DefaultConfig returns built-in defaults.
func DefaultConfig() Config { return config.Default() }

// LoadConfig loads configuration using the approved precedence order. Errors
// are returned as stable structured Error values with wrapped causes.
func LoadConfig(opts LoadOptions) (Config, error) {
	cfg, err := config.Load(opts)
	if err != nil {
		return Config{}, wrapConfigError(err)
	}
	return cfg, nil
}

func wrapConfigError(err error) *Error {
	if err == nil {
		return nil
	}
	var apiErr *Error
	if errors.As(err, &apiErr) {
		return apiErr
	}
	code := "INVALID_CONFIG"
	if errors.Is(err, config.ErrConfigRead) {
		code = "CONFIG_READ_ERROR"
	}
	return NewError(code, err.Error(), false, err)
}

// Error is the stable, machine-readable error structure used at interface
// boundaries. Code is stable; Message is human-readable; Retryable indicates
// whether repeating the request may succeed.
type Error struct {
	Code      string `json:"error"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	cause     error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Message
}

// Unwrap exposes an underlying cause, if any, for errors.Is/errors.As.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// NewError creates a structured error with an optional wrapped cause.
func NewError(code, message string, retryable bool, cause error) *Error {
	return &Error{Code: code, Message: message, Retryable: retryable, cause: cause}
}

// ErrNotImplemented is returned by capability skeletons until their milestones.
var ErrNotImplemented = &Error{
	Code:      "NOT_IMPLEMENTED",
	Message:   "capability is not implemented in this milestone",
	Retryable: false,
}

// SearchRequest is the typed input for Search.
type SearchRequest struct {
	Query        string `json:"query"`
	ForceRefresh bool   `json:"force_refresh,omitempty"`
}

// SearchResult is one attributed search result.
type SearchResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
	Provider    string `json:"provider,omitempty"`
}

// SearchResponse is the typed output for Search.
type SearchResponse struct {
	Results []SearchResult `json:"results"`
	Partial bool           `json:"partial,omitempty"`
}

// ExtractRequest is the typed input for Extract.
type ExtractRequest struct {
	URL      string `json:"url"`
	Query    string `json:"query,omitempty"`
	Format   string `json:"format,omitempty"`
	Mode     string `json:"mode,omitempty"`
	MaxChars int    `json:"max_chars,omitempty"`
}

// ExtractResponse is the typed output for Extract.
type ExtractResponse struct {
	URL     string `json:"url"`
	Title   string `json:"title,omitempty"`
	Content string `json:"content"`
	Omitted bool   `json:"omitted,omitempty"`
}

// BrowseRequest is the typed input for Browse.
type BrowseRequest struct {
	URL    string `json:"url"`
	Engine string `json:"engine,omitempty"`
}

// BrowseResponse is the typed output for Browse.
type BrowseResponse struct {
	URL      string `json:"url"`
	Snapshot string `json:"snapshot"`
}

// CrawlRequest is the typed input for Crawl.
type CrawlRequest struct {
	URL      string `json:"url"`
	Scope    string `json:"scope,omitempty"`
	Query    string `json:"query,omitempty"`
	MaxPages int    `json:"max_pages,omitempty"`
}

// CrawlPage is one entry in a crawl index.
type CrawlPage struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
	Chars int    `json:"chars,omitempty"`
}

// CrawlResponse is the typed output for Crawl.
type CrawlResponse struct {
	Index []CrawlPage `json:"index"`
}

// DoctorCheck is one diagnostic result.
type DoctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// DoctorReport is the diagnostic report returned by Doctor.
type DoctorReport struct {
	FoundationReady bool          `json:"foundation_ready"`
	Checks          []DoctorCheck `json:"checks"`
}

// Client is the public typed FeatherBrowser client.
type Client struct {
	cfg     Config
	network *network.Client
}

// New constructs a client from configuration. It validates configuration and
// shared security/network foundations.
func New(cfg Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, wrapConfigError(err)
	}
	netClient, err := network.New(cfg)
	if err != nil {
		return nil, wrapConfigError(err)
	}
	return &Client{cfg: cfg, network: netClient}, nil
}

// Config returns a copy of the client's effective configuration.
func (c *Client) Config() Config { return c.cfg }

// Close releases client resources.
func (c *Client) Close() error {
	if c == nil || c.network == nil {
		return nil
	}
	return c.network.Close()
}

// Doctor reports foundation readiness and not-yet-implemented capabilities.
func (c *Client) Doctor(ctx context.Context) (DoctorReport, error) {
	if ctx == nil {
		return DoctorReport{}, NewError("INVALID_ARGUMENT", "context must not be nil", false, nil)
	}
	if err := ctx.Err(); err != nil {
		return DoctorReport{}, NewError("CANCELED", err.Error(), false, err)
	}
	tlsDetail := "verification enabled; system trust roots"
	if c.cfg.Security.TLSCAFile != "" {
		tlsDetail = "verification enabled; custom CA file loaded"
	}
	offlineStatus := "disabled"
	if c.cfg.Security.Offline {
		offlineStatus = "enabled"
	}
	privateStatus := "blocked by default"
	if c.cfg.Security.AllowPrivateNetwork {
		privateStatus = "explicitly allowed"
	}
	return DoctorReport{
		FoundationReady: true,
		Checks: []DoctorCheck{
			{Name: "configuration", Status: "available", Detail: "validated"},
			{Name: "shared networking", Status: "available", Detail: "bounded HTTP client ready"},
			{Name: "TLS verification", Status: "available", Detail: tlsDetail},
			{Name: "offline mode", Status: "available", Detail: offlineStatus},
			{Name: "private-network protection", Status: "available", Detail: privateStatus},
			{Name: "search providers", Status: "not_implemented", Detail: "planned for Milestone 2"},
			{Name: "extraction", Status: "not_implemented", Detail: "planned for Milestone 3"},
			{Name: "local storage", Status: "not_implemented", Detail: "planned for Milestone 4"},
			{Name: "browsing", Status: "not_implemented", Detail: "planned for Milestone 5 (Chromium optional)"},
			{Name: "crawling", Status: "not_implemented", Detail: "planned for Milestone 6"},
			{Name: "HTTP API and MCP", Status: "not_implemented", Detail: "planned for Milestone 7"},
		},
	}, nil
}

// Search is the typed search entry point. It is a skeleton in Milestone 1.
func (c *Client) Search(ctx context.Context, request SearchRequest) (SearchResponse, error) {
	if err := validateContext(ctx); err != nil {
		return SearchResponse{}, err
	}
	return SearchResponse{}, ErrNotImplemented
}

// Extract is the typed extraction entry point. It is a skeleton in Milestone 1.
func (c *Client) Extract(ctx context.Context, request ExtractRequest) (ExtractResponse, error) {
	if err := validateContext(ctx); err != nil {
		return ExtractResponse{}, err
	}
	return ExtractResponse{}, ErrNotImplemented
}

// Browse is the typed browsing entry point. It is a skeleton in Milestone 1.
func (c *Client) Browse(ctx context.Context, request BrowseRequest) (BrowseResponse, error) {
	if err := validateContext(ctx); err != nil {
		return BrowseResponse{}, err
	}
	return BrowseResponse{}, ErrNotImplemented
}

// Crawl is the typed crawling entry point. It is a skeleton in Milestone 1.
func (c *Client) Crawl(ctx context.Context, request CrawlRequest) (CrawlResponse, error) {
	if err := validateContext(ctx); err != nil {
		return CrawlResponse{}, err
	}
	return CrawlResponse{}, ErrNotImplemented
}

func validateContext(ctx context.Context) error {
	if ctx == nil {
		return NewError("INVALID_ARGUMENT", "context must not be nil", false, nil)
	}
	if err := ctx.Err(); err != nil {
		return NewError("CANCELED", err.Error(), false, err)
	}
	return nil
}
