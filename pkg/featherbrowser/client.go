// Package featherbrowser is FeatherBrowser's public Go library. It provides a
// typed, context-aware client that wraps the same core used by the CLI and
// future interfaces. Capability methods are skeletons in Milestone 1 and
// return a structured NOT_IMPLEMENTED error until their milestones begin.
package featherbrowser

import (
	"context"
	"errors"
	"strings"

	"github.com/ZianConradie/FeatherBrowser/internal/config"
	"github.com/ZianConradie/FeatherBrowser/internal/network"
	"github.com/ZianConradie/FeatherBrowser/internal/search"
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

// ErrorCode exposes the stable error code to provider adapters that return a
// public structured error.
func (e *Error) ErrorCode() string {
	if e == nil {
		return ""
	}
	return e.Code
}

// ErrorRetryable exposes the retryable status to provider adapters.
func (e *Error) ErrorRetryable() bool {
	if e == nil {
		return false
	}
	return e.Retryable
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

// SearchRequest is the typed input for Search. Query is passed verbatim to
// providers and is never rewritten or expanded.
type SearchRequest = search.Request

// SearchResult is one aggregated, attributed search result.
type SearchResult = search.Result

// SearchResponse is the typed output for Search, including retrieval time,
// cache status, partial-success state and per-provider statuses.
type SearchResponse = search.Response

// ProviderStatus reports the outcome for one attempted search provider.
type ProviderStatus = search.ProviderStatus

// SearchProvider is the independent provider adapter contract. Custom provider
// implementations can be supplied with NewWithSearchProviders.
type SearchProvider = search.Provider

// ProviderRequest is passed to a provider adapter with the query unchanged.
type ProviderRequest = search.ProviderRequest

// ProviderResult is one raw provider result.
type ProviderResult = search.ProviderResult

// ProviderResponse is the raw response from a provider.
type ProviderResponse = search.ProviderResponse

// ProviderStats is a snapshot of locally collected adaptive selection
// statistics for one provider.
type ProviderStats = search.ProviderStats

// ProviderError is a classified provider failure that custom providers can
// return so the engine preserves stable error codes and retryability.
type ProviderError = search.ProviderError

// NewProviderError creates a classified provider failure.
func NewProviderError(code, message string, retryable bool, cause error) *ProviderError {
	return search.NewProviderError(code, message, retryable, cause)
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
	search  *search.Engine
}

// New constructs a client from configuration with the default keyless search
// providers. It validates configuration and shared security/network
// foundations.
func New(cfg Config) (*Client, error) {
	return newClient(cfg, nil)
}

// NewWithSearchProviders constructs a client with explicit search providers.
// A nil slice selects the default keyless providers; a non-nil empty slice
// configures no providers.
func NewWithSearchProviders(cfg Config, providers []SearchProvider) (*Client, error) {
	if providers == nil {
		return newClient(cfg, nil)
	}
	return newClient(cfg, providers)
}

func newClient(cfg Config, providers []SearchProvider) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, wrapConfigError(err)
	}
	netClient, err := network.New(cfg)
	if err != nil {
		return nil, wrapConfigError(err)
	}
	if providers == nil {
		providers = search.NewDefaultProviders(netClient)
	}
	engine, err := search.NewEngine(search.EngineOptions{
		Config:    cfg,
		Providers: providers,
	})
	if err != nil {
		_ = netClient.Close()
		return nil, NewError("INVALID_CONFIG", err.Error(), false, err)
	}
	return &Client{cfg: cfg, network: netClient, search: engine}, nil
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
	searchDetail := "no providers configured"
	if c.search != nil {
		names := c.search.ProviderNames()
		if len(names) > 0 {
			searchDetail = "providers: " + strings.Join(names, ", ")
		}
	}
	cacheDetail := "disabled"
	if c.cfg.Cache.Enabled {
		cacheDetail = "enabled; TTL " + c.cfg.Cache.TTL.String()
		if c.cfg.Cache.Dir != "" {
			cacheDetail += "; directory " + c.cfg.Cache.Dir
		} else {
			cacheDetail += " (in-memory session cache)"
		}
	}
	return DoctorReport{
		FoundationReady: true,
		Checks: []DoctorCheck{
			{Name: "configuration", Status: "available", Detail: "validated"},
			{Name: "shared networking", Status: "available", Detail: "bounded HTTP client ready"},
			{Name: "TLS verification", Status: "available", Detail: tlsDetail},
			{Name: "offline mode", Status: "available", Detail: offlineStatus},
			{Name: "private-network protection", Status: "available", Detail: privateStatus},
			{Name: "search providers", Status: "available", Detail: searchDetail},
			{Name: "search cache", Status: "available", Detail: cacheDetail},
			{Name: "extraction", Status: "not_implemented", Detail: "planned for Milestone 3"},
			{Name: "local storage", Status: "not_implemented", Detail: "planned for Milestone 4"},
			{Name: "browsing", Status: "not_implemented", Detail: "planned for Milestone 5 (Chromium optional)"},
			{Name: "crawling", Status: "not_implemented", Detail: "planned for Milestone 6"},
			{Name: "HTTP API and MCP", Status: "not_implemented", Detail: "planned for Milestone 7"},
		},
	}, nil
}

// Search executes a typed metasearch request through the shared core. Partial
// provider failures are returned as successful responses with Partial set;
// failure of every attempted provider returns a structured SEARCH_FAILED error.
func (c *Client) Search(ctx context.Context, request SearchRequest) (SearchResponse, error) {
	if err := validateContext(ctx); err != nil {
		return SearchResponse{}, err
	}
	if c == nil || c.search == nil {
		return SearchResponse{}, NewError("INTERNAL_ERROR", "search engine is not initialized", false, nil)
	}
	response, err := c.search.Search(ctx, request)
	if err != nil {
		return SearchResponse{}, wrapSearchError(err)
	}
	return response, nil
}

// SearchProviderStats returns locally collected adaptive provider statistics.
func (c *Client) SearchProviderStats() []ProviderStats {
	if c == nil || c.search == nil {
		return nil
	}
	return c.search.ProviderStats()
}

func wrapSearchError(err error) *Error {
	if err == nil {
		return nil
	}
	var apiErr *Error
	if errors.As(err, &apiErr) {
		return apiErr
	}
	switch {
	case errors.Is(err, context.Canceled):
		return NewError("CANCELED", err.Error(), false, err)
	case errors.Is(err, context.DeadlineExceeded):
		return NewError("TIMEOUT", err.Error(), true, err)
	case errors.Is(err, search.ErrInvalidSearch):
		return NewError("INVALID_ARGUMENT", err.Error(), false, err)
	case errors.Is(err, search.ErrNoProvider):
		return NewError("NO_PROVIDER", err.Error(), false, err)
	case errors.Is(err, search.ErrAllProvidersFailed):
		retryable := true
		var allErr *search.AllProvidersError
		if errors.As(err, &allErr) {
			retryable = allErr.Retryable
		}
		return NewError("SEARCH_FAILED", err.Error(), retryable, err)
	default:
		return NewError("INTERNAL_ERROR", err.Error(), false, err)
	}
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
