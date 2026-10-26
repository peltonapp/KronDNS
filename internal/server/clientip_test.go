package server

import (
	"net/http"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	old := TrustedProxies
	defer func() { TrustedProxies = old }()
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12")}

	cases := []struct {
		name    string
		proxies []netip.Prefix
		remote  string
		xff     []string
		real    string
		want    string
	}{
		{"no proxies configured ignores headers", nil, "10.0.0.5:4000", []string{"203.0.113.9"}, "", "10.0.0.5"},
		{"direct client cannot spoof", proxies, "198.51.100.7:4000", []string{"203.0.113.9"}, "203.0.113.9", "198.51.100.7"},
		{"one proxy", proxies, "10.0.0.5:4000", []string{"203.0.113.9"}, "", "203.0.113.9"},
		{"two proxies, rightmost untrusted", proxies, "10.0.0.5:4000", []string{"198.51.100.1, 203.0.113.9, 172.20.0.3"}, "", "203.0.113.9"},
		{"client-supplied prefix is not believed", proxies, "10.0.0.5:4000", []string{"1.2.3.4, 203.0.113.9"}, "", "203.0.113.9"},
		{"x-real-ip when there is no x-forwarded-for", proxies, "10.0.0.5:4000", nil, "203.0.113.9", "203.0.113.9"},
		{"garbage falls back to the peer", proxies, "10.0.0.5:4000", []string{"not-an-ip"}, "", "10.0.0.5"},
		{"ipv6 client", proxies, "10.0.0.5:4000", []string{"2001:db8::1"}, "", "2001:db8::1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			TrustedProxies = c.proxies
			r, _ := http.NewRequest("GET", "/", nil)
			r.RemoteAddr = c.remote
			for _, v := range c.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if c.real != "" {
				r.Header.Set("X-Real-IP", c.real)
			}
			if got := clientIP(r); got != c.want {
				t.Fatalf("clientIP = %q, want %q", got, c.want)
			}
		})
	}
}
