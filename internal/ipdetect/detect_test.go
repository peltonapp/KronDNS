package ipdetect

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func echo(t *testing.T, body string, status int) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body + "\n"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func detector(urls ...string) *Detector {
	return &Detector{
		HTTPS: urls,
		// Tests talk to loopback servers over plain HTTP, so skip the public-only dialer.
		client: func(string) *http.Client { return &http.Client{Timeout: 2 * time.Second} },
		stun:   func(string, string, time.Duration) (net.IP, error) { return nil, net.ErrClosed },
	}
}

func TestQuorumAcceptsAgreement(t *testing.T) {
	d := detector(echo(t, "203.0.113.5", 200), echo(t, "203.0.113.5", 200), echo(t, "198.51.100.9", 200))
	// Every source answers on the "v4" and "v6" attempts alike in this fake; only
	// IPv4 answers count for v4, and none are IPv6.
	r := d.Detect(context.Background())
	if r.V4 != netip.MustParseAddr("203.0.113.5") {
		t.Fatalf("V4 = %v", r.V4)
	}
	if r.V6.IsValid() {
		t.Fatalf("V6 = %v, want none", r.V6)
	}
}

func TestDisagreementYieldsNoAnswer(t *testing.T) {
	d := detector(echo(t, "203.0.113.5", 200), echo(t, "198.51.100.9", 200))
	if r := d.Detect(context.Background()); r.V4.IsValid() {
		t.Fatalf("two sources disagreeing produced %v", r.V4)
	}
}

func TestBrokenSourcesAreIgnored(t *testing.T) {
	d := detector(echo(t, "203.0.113.5", 200), echo(t, "203.0.113.5", 200), echo(t, "<html>oops</html>", 200), echo(t, "203.0.113.99", 500))
	if r := d.Detect(context.Background()); r.V4 != netip.MustParseAddr("203.0.113.5") {
		t.Fatalf("V4 = %v", r.V4)
	}
}

func TestSingleSourceNeverReachesQuorumOfTwo(t *testing.T) {
	d := detector(echo(t, "203.0.113.5", 200), echo(t, "garbage", 200))
	if r := d.Detect(context.Background()); r.V4.IsValid() {
		t.Fatalf("one source alone was trusted: %v", r.V4)
	}
}

func TestIPv6Quorum(t *testing.T) {
	d := detector(echo(t, "2001:db8::1", 200), echo(t, "2001:db8::1", 200))
	r := d.Detect(context.Background())
	if r.V6 != netip.MustParseAddr("2001:db8::1") || r.V4.IsValid() {
		t.Fatalf("result = %+v", r)
	}
}

func TestPublicOnlyBlocksInternalRanges(t *testing.T) {
	for _, a := range []string{"127.0.0.1:80", "10.0.0.5:443", "192.168.1.1:443", "169.254.169.254:80", "[::1]:80", "[fe80::1]:80"} {
		if err := publicOnly("tcp", a, nil); err == nil {
			t.Errorf("%s allowed", a)
		}
	}
	if err := publicOnly("tcp", "203.0.113.5:443", nil); err != nil {
		t.Errorf("public address blocked: %v", err)
	}
}

func TestRealClientRefusesLoopbackEndpoint(t *testing.T) {
	url := echo(t, "203.0.113.5", 200)
	d := &Detector{HTTPS: []string{url}} // default client, SSRF guard active
	if ip, err := d.fetch(context.Background(), "tcp4", url); err == nil {
		t.Fatalf("fetched a loopback endpoint: %v", ip)
	}
}
