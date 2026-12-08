package netsafe

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPublicAddressRules(t *testing.T) {
	for ip, public := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "::1": false, "10.1.2.3": false, "192.168.0.9": false,
		"172.16.5.5": false, "169.254.169.254": false, "0.0.0.0": false, "fc00::1": false, "fe80::1": false, "::ffff:127.0.0.1": false, "224.0.0.1": false,
	} {
		if PublicAddr(netip.MustParseAddr(ip)) != public {
			t.Errorf("PublicAddr(%s) should be %v", ip, public)
		}
	}
}

func TestClientRefusesPrivateUnlessAllowedAndNeverRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}
	}))
	defer srv.Close() // 127.0.0.1
	if _, err := Client(false, time.Second).Get(srv.URL); err == nil || !strings.Contains(err.Error(), "private network") {
		t.Fatalf("loopback must be refused: %v", err)
	}
	resp, err := Client(true, time.Second).Get(srv.URL + "/redir")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("a redirect is returned as it is, got %d", resp.StatusCode)
	}
}
