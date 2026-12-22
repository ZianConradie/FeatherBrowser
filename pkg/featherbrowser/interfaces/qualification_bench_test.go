package interfaces

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	fb "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
)

func BenchmarkQualificationHTTP(b *testing.B) {
	cfg := fb.DefaultConfig()
	cfg.Cache.Dir = ""
	c, err := fb.New(cfg)
	if err != nil {
		b.Fatal(err)
	}
	defer c.Close()
	h, err := NewHTTPHandler(c, HTTPOptions{})
	if err != nil {
		b.Fatal(err)
	}
	defer h.Close()
	server := httptest.NewServer(h)
	defer server.Close()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			resp, err := http.Post(server.URL+"/v1/doctor", "application/json", bytes.NewBufferString("{}"))
			if err != nil {
				b.Error(err)
				return
			}
			_, err = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if err != nil || resp.StatusCode != 200 {
				b.Errorf("status %d: %v", resp.StatusCode, err)
				return
			}
		}
	})
}
func BenchmarkQualificationMCP(b *testing.B) {
	cfg := fb.DefaultConfig()
	cfg.Cache.Dir = ""
	c, err := fb.New(cfg)
	if err != nil {
		b.Fatal(err)
	}
	defer c.Close()
	line := []byte("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"server/discover\",\"params\":{\"_meta\":{\"io.modelcontextprotocol/protocolVersion\":\"2026-07-28\",\"io.modelcontextprotocol/clientCapabilities\":{}}}}\n")
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := ServeMCP(context.Background(), c, bytes.NewReader(line), io.Discard); err != nil {
			b.Fatal(err)
		}
	}
}
