package security

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestDialPinsResolvedAddresses(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(map[bool]string{false: "pin", true: "mixed"}[mixed], func(t *testing.T) {
			sock, err := net.ListenPacket("udp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer sock.Close()
			var queries atomic.Int64
			go func() {
				buf := make([]byte, 4096)
				for {
					n, addr, e := sock.ReadFrom(buf)
					if e != nil {
						return
					}
					var q dnsmessage.Message
					if q.Unpack(buf[:n]) != nil || len(q.Questions) != 1 {
						continue
					}
					question := q.Questions[0]
					reply := dnsmessage.Message{Header: dnsmessage.Header{ID: q.ID, Response: true, RecursionAvailable: true}, Questions: q.Questions}
					if question.Type == dnsmessage.TypeA {
						count := queries.Add(1)
						ips := [][4]byte{{127, 0, 0, 1}}
						if count > 1 {
							ips = [][4]byte{{127, 0, 0, 2}}
						}
						if mixed {
							ips = [][4]byte{{8, 8, 8, 8}, {127, 0, 0, 1}}
						}
						for _, ip := range ips {
							reply.Answers = append(reply.Answers, dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: question.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 0}, Body: &dnsmessage.AResource{A: ip}})
						}
					}
					data, e := reply.Pack()
					if e == nil {
						_, _ = sock.WriteTo(data, addr)
					}
				}
			}()
			resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "udp", sock.LocalAddr().String())
			}}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
			defer srv.Close()
			port := strings.TrimPrefix(srv.Listener.Addr().String(), "127.0.0.1:")
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			p := Policy{AllowPrivateNetwork: !mixed, Resolver: resolver}
			conn, err := p.DialContext(ctx, "tcp", net.JoinHostPort("rebind.test.", port))
			if mixed {
				if !errors.Is(err, ErrBlockedPrivateNetwork) {
					t.Fatalf("mixed DNS accepted: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			addr, ok := netip.AddrFromSlice(conn.RemoteAddr().(*net.TCPAddr).IP)
			if !ok || addr.Unmap() != netip.MustParseAddr("127.0.0.1") || queries.Load() != 1 {
				t.Fatalf("unexpected destination %v, queries %d", conn.RemoteAddr(), queries.Load())
			}
		})
	}
}
