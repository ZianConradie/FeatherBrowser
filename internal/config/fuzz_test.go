package config

import "testing"

func FuzzParseTOML(f *testing.F) {
	seeds := []string{
		"",
		"[network]\ntimeout = \"30s\"\n",
		"[security]\noffline = true\nallow_private_network = false\n",
		"[search]\ndepth = \"standard\"\nmax_results = 10\n",
		"[extract]\nformat = \"markdown\"\nmax_chars = 12000\n",
		"[cache]\nenabled = true\nttl = \"24h\"\n",
		"[browser]\nengine = \"auto\"\nheadless = true\n",
		"[logging]\nlevel = \"warn\"\n",
		"not toml = = =",
		"[network]\nunknown = true\n",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, err := ParseTOML(data)
		if err != nil {
			return
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("ParseTOML returned invalid configuration: %v", err)
		}
	})
}
