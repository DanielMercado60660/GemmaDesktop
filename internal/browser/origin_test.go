package browser

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

// The approved URL spells the default port; clients (Chrome) drop it.
func TestProxyApprovedExplicitDefaultPort(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.Write([]byte("approved")) }))
	defer upstream.Close()
	p, err := newOriginProxy()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = p.approve("http://127.0.0.1:80/"); err != nil {
		t.Fatal(err)
	}
	// Port 80 cannot be bound in tests; send the pinned dial to the fixture.
	p.mu.Lock()
	p.transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
	}}
	p.mu.Unlock()
	proxy, _ := url.Parse(p.URL())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}}
	for _, target := range []string{"http://127.0.0.1/", "http://127.0.0.1:80/"} {
		res, err := client.Get(target)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: status %d, want 200", target, res.StatusCode)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("upstream calls %d, want 2", calls.Load())
	}
	for _, target := range []string{"http://127.0.0.1:443/", "http://127.0.0.1:8080/", "http://127.0.0.1./", "http://localhost/"} {
		res, err := client.Get(target)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Fatalf("%s: status %d, want 403", target, res.StatusCode)
		}
	}
	// http.Client strips userinfo before proxying, so send these raw.
	for _, raw := range []string{"GET http://user@127.0.0.1/ HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n", "GET http://127.0.0.1:/ HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"} {
		c, err := net.Dial("tcp", p.listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		line := make([]byte, 12)
		if _, err = c.Write([]byte(raw)); err == nil {
			_, err = io.ReadFull(c, line)
		}
		c.Close()
		if err != nil || string(line) != "HTTP/1.1 403" {
			t.Fatalf("%q: %q %v, want 403", raw, line, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("different origin reached upstream")
	}
}

// Manager.read compares location.href to the approved URL through sameOrigin.
func TestSameOriginBoundary(t *testing.T) {
	cases := []struct {
		approved, scheme, host string
		want                   bool
	}{
		{"http://127.0.0.1:80/", "http", "127.0.0.1", true},
		{"http://127.0.0.1/", "http", "127.0.0.1:80", true},
		{"https://Example.com:443/", "https", "example.com", true},
		{"https://example.com/", "HTTPS", "EXAMPLE.com:443", true},
		{"http://[::1]:80/", "http", "[::1]", true},
		{"http://h:8080/", "http", "h:8080", true},
		{"http://h:80/", "https", "h", false},
		{"http://h:80/", "https", "h:80", false},
		{"http://h:443/", "https", "h", false},
		{"http://h:443/", "http", "h", false},
		{"https://h:80/", "http", "h", false},
		{"https://h:80/", "https", "h", false},
		{"http://h/", "http", "h:443", false},
		{"http://h/", "http", "h:8080", false},
		{"http://h:8080/", "http", "h", false},
		{"http://h/", "http", "other", false},
		{"http://h/", "http", "h.", false},
		{"http://h/", "http", "h:", false},
		{"http://h/", "http", "h:080", false},
		{"http://h/", "http", "h@other", false},
		{"http://h/", "http", "other@h", false},
		{"http://h/", "http", "", false},
		{"http://[::1]/", "http", "::1", false},
		{"http://[::1]/", "http", "[::1%25en0]", false},
		{"http://h/", "ftp", "h", false},
		{"http://h/", "http", "[h]", false},
		{"http://h/", "http", "[h]:80", false},
		{"http://[::1]/", "http", "[::1]:", false},
		{"http://i.example/", "http", "\u0130.example", false},
		{"http://h/", "http", "h:+80", false},
	}
	for _, c := range cases {
		approved, err := url.Parse(c.approved)
		if err != nil {
			t.Fatal(err)
		}
		if got := sameOrigin(c.scheme, c.host, approved); got != c.want {
			t.Errorf("approved %s vs %s://%s: got %v, want %v", c.approved, c.scheme, c.host, got, c.want)
		}
	}
}

func TestProxyConnectExplicitDefaultPort(t *testing.T) {
	var dials atomic.Int32
	upstream, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	go func() {
		for {
			c, err := upstream.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	p, err := newOriginProxy()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = p.approve("https://127.0.0.1:443/"); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		dials.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, upstream.Addr().String())
	}}
	p.mu.Unlock()
	connect := func(target string) string {
		c, err := net.Dial("tcp", p.listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if _, err = c.Write([]byte("CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n\r\n")); err != nil {
			t.Fatal(err)
		}
		line := make([]byte, 12)
		if _, err = io.ReadFull(c, line); err != nil {
			t.Fatal(err)
		}
		return string(line)
	}
	if got := connect("127.0.0.1:443"); got != "HTTP/1.1 200" {
		t.Fatalf("approved tunnel: %q", got)
	}
	for _, target := range []string{"127.0.0.1:80", "127.0.0.1:8443", "127.0.0.1.:443", "localhost:443"} {
		if got := connect(target); got != "HTTP/1.1 403" {
			t.Fatalf("%s: %q, want 403", target, got)
		}
	}
	if dials.Load() != 1 {
		t.Fatalf("dials %d, want 1", dials.Load())
	}
}
