package search

import "testing"

func TestCanonicalizeURL(t *testing.T) {
	tests := []struct {
		name           string
		raw            string
		wantNormalized string
		wantCanonical  string
		wantOK         bool
	}{
		{
			name:           "default port fragment trailing slash and host case",
			raw:            "HTTPS://Example.COM:443/Path/?utm_source=newsletter&b=2&a=1#section",
			wantNormalized: "https://example.com/Path?a=1&b=2",
			wantCanonical:  "https://example.com/Path?a=1&b=2",
			wantOK:         true,
		},
		{
			name:           "www equivalent canonical and root slash",
			raw:            "https://www.example.com/",
			wantNormalized: "https://www.example.com/",
			wantCanonical:  "https://example.com/",
			wantOK:         true,
		},
		{
			name:           "tracking parameters only removed",
			raw:            "http://example.com:80/page?fbclid=1&gclid=2&keep=x&utm_medium=email&utm_campaign=c",
			wantNormalized: "http://example.com/page?keep=x",
			wantCanonical:  "http://example.com/page?keep=x",
			wantOK:         true,
		},
		{
			name:           "query values sorted deterministically",
			raw:            "https://example.com/search?a=z&a=a&b=2",
			wantNormalized: "https://example.com/search?a=a&a=z&b=2",
			wantCanonical:  "https://example.com/search?a=a&a=z&b=2",
			wantOK:         true,
		},
		{
			name:           "empty query marker removed",
			raw:            "https://example.com/page?",
			wantNormalized: "https://example.com/page",
			wantCanonical:  "https://example.com/page",
			wantOK:         true,
		},
		{
			name:           "repeated trailing slashes collapsed to canonical path",
			raw:            "http://example.com///path///",
			wantNormalized: "http://example.com///path",
			wantCanonical:  "http://example.com///path",
			wantOK:         true,
		},
		{
			name:           "root repeated slashes preserved as root",
			raw:            "https://example.com///",
			wantNormalized: "https://example.com/",
			wantCanonical:  "https://example.com/",
			wantOK:         true,
		},
		{
			name: "malformed IPv6 host rejected",
			raw:  "http://::",
		},
		{
			name:           "custom port preserved",
			raw:            "https://example.com:8443/path/",
			wantNormalized: "https://example.com:8443/path",
			wantCanonical:  "https://example.com:8443/path",
			wantOK:         true,
		},
		{
			name: "userinfo rejected",
			raw:  "https://user:secret@example.com/private",
		},
		{
			name: "javascript scheme rejected",
			raw:  "javascript:alert(1)",
		},
		{
			name: "ftp scheme rejected",
			raw:  "ftp://example.com/file",
		},
		{
			name: "missing host rejected",
			raw:  "https:///path",
		},
		{
			name: "surrounding whitespace rejected",
			raw:  " https://example.com/",
		},
		{
			name: "malformed url rejected",
			raw:  "https://exa mple.com/",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			normalized, canonical, ok := CanonicalizeURL(tt.raw)
			if ok != tt.wantOK {
				t.Fatalf("CanonicalizeURL(%q) ok = %v, want %v (normalized=%q canonical=%q)", tt.raw, ok, tt.wantOK, normalized, canonical)
			}
			if !ok {
				if normalized != "" || canonical != "" {
					t.Fatalf("rejected URL returned values %q/%q", normalized, canonical)
				}
				return
			}
			if normalized != tt.wantNormalized || canonical != tt.wantCanonical {
				t.Fatalf("CanonicalizeURL(%q) = (%q, %q), want (%q, %q)", tt.raw, normalized, canonical, tt.wantNormalized, tt.wantCanonical)
			}
		})
	}
}

func FuzzCanonicalizeURL(f *testing.F) {
	seeds := []string{
		"https://example.com/",
		"https://www.example.com/path/?utm_source=x&b=2&a=1#frag",
		"http://example.com:80/a//b/",
		"https://[::1]:8443/path",
		"https://user:pass@example.com/",
		"javascript:alert(1)",
		"",
		"https://example.com/?a=%zz",
		"not a url",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		normalized, canonical, ok := CanonicalizeURL(raw)
		if !ok {
			if normalized != "" || canonical != "" {
				t.Fatalf("rejected URL returned values %q/%q", normalized, canonical)
			}
			return
		}
		if normalized == "" || canonical == "" {
			t.Fatalf("accepted URL returned empty values: %q", raw)
		}
		_, canonicalAgain, okAgain := CanonicalizeURL(normalized)
		if !okAgain {
			t.Fatalf("normalized URL %q was rejected on re-validation", normalized)
		}
		if canonicalAgain != canonical {
			t.Fatalf("canonicalization not stable for %q: %q then %q", raw, canonical, canonicalAgain)
		}
	})
}
