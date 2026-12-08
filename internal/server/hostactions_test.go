package server

import (
	"context"
	"net/http"
	"net/netip"
	"testing"

	"github.com/peltonapp/krondns/internal/ipdetect"
	"github.com/peltonapp/krondns/internal/store/db"
)

func (v *dnsEnv) hostFor(t *testing.T, domain, mode string, c *http.Cookie) int64 {
	t.Helper()
	var p providerJSON
	decodeInto(t, v.post(t, "/api/providers", map[string]any{"kind": "cloudflare", "name": "cf-" + domain, "credentials": map[string]string{"apiToken": "t"}}, c), &p)
	rec := v.post(t, "/api/hosts", map[string]any{"domain": domain, "mode": mode, "providerId": p.ID}, c)
	if rec.Code != 201 {
		t.Fatalf("create host %s = %d %s", domain, rec.Code, rec.Body)
	}
	var out struct{ Host hostJSON }
	decodeInto(t, rec, &out)
	return out.Host.ID
}

func TestSyncHostsFromTheUI(t *testing.T) {
	v := newDNSEnv(t)
	auto := v.hostFor(t, "auto.example.com", "detect", v.admin)
	pushed := v.hostFor(t, "pushed.example.com", "push", v.admin)

	var detected []string
	*v.detect = func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error) {
		for _, h := range hosts {
			detected = append(detected, h.Name)
		}
		return ipdetect.Result{V4: netip.MustParseAddr("203.0.113.9")}, nil
	}

	if rec := do(t, v.h, "POST", "/api/hosts/sync", map[string]any{}); rec.Code != 401 {
		t.Fatalf("anonymous = %d", rec.Code)
	}
	var out struct {
		Hosts    []triggeredHost
		Detected map[string]string
		Missing  int
	}
	rec := v.post(t, "/api/hosts/sync", map[string]any{"ids": []int64{pushed}}, v.admin)
	decodeInto(t, rec, &out)
	if rec.Code != 200 || len(out.Hosts) != 1 || out.Hosts[0].Name != "pushed.example.com" || len(detected) != 0 {
		t.Fatalf("one push host: %d %s (detected %v)", rec.Code, rec.Body, detected)
	}
	// Pressing it again straight away is refused, so a stuck button cannot hammer providers.
	if rec := v.post(t, "/api/hosts/sync", map[string]any{}, v.admin); rec.Code != 429 {
		t.Fatalf("second call = %d", rec.Code)
	}
	_ = auto
}

func TestSyncAllRunsDetectionOnceForAutoHosts(t *testing.T) {
	v := newDNSEnv(t)
	v.hostFor(t, "a.example.com", "detect", v.admin)
	v.hostFor(t, "b.example.com", "detect", v.admin)
	v.hostFor(t, "c.example.com", "push", v.admin)
	calls := 0
	*v.detect = func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error) {
		calls++
		if len(hosts) != 2 {
			t.Errorf("detection was asked about %d hosts, want the 2 auto-detect ones", len(hosts))
		}
		return ipdetect.Result{V4: netip.MustParseAddr("203.0.113.9")}, nil
	}
	var out struct {
		Hosts    []triggeredHost
		Detected map[string]string
	}
	rec := v.post(t, "/api/hosts/sync", map[string]any{}, v.admin)
	decodeInto(t, rec, &out)
	if rec.Code != 200 || len(out.Hosts) != 3 || calls != 1 || out.Detected["ipv4"] != "203.0.113.9" {
		t.Fatalf("sync all: %d %s calls=%d", rec.Code, rec.Body, calls)
	}
}

func TestSyncNeverTouchesOtherUsersHosts(t *testing.T) {
	v := newDNSEnv(t)
	v.createUser(t, "sam", "user")
	sam := v.login(t, "sam", "a long passphrase")
	theirs := v.hostFor(t, "sam.example.com", "push", sam)
	v.hostFor(t, "mine.example.com", "push", v.admin)

	rec := v.post(t, "/api/hosts/sync", map[string]any{"ids": []int64{theirs}}, v.admin)
	if rec.Code != 404 {
		t.Errorf("syncing someone else's host = %d %s", rec.Code, rec.Body)
	}
	if rec := v.post(t, "/api/hosts/bulk-delete", map[string]any{"ids": []int64{theirs}}, v.admin); rec.Code != 200 {
		t.Fatalf("bulk delete = %d", rec.Code)
	}
	var list []hostJSON
	decodeList(t, do(t, v.h, "GET", "/api/hosts", nil, sam), &list)
	if len(list) != 1 {
		t.Errorf("another user's host was deleted: %+v", list)
	}
}

func TestRecheckIPIsFreshEvenWithinTheThrottleWindow(t *testing.T) {
	v := newDNSEnv(t)
	v.hostFor(t, "auto.example.com", "detect", v.admin)
	calls := 0
	*v.detect = func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error) {
		calls++
		return ipdetect.Result{V4: netip.MustParseAddr("203.0.113.9"), V6: netip.MustParseAddr("2001:db8::9")}, nil
	}
	// A webhook call fills the 15 s detection cache first.
	token := v.apiToken(t, v.admin)
	if rec := v.trigger(token, ""); rec.Code != 200 || calls != 1 {
		t.Fatalf("trigger = %d calls=%d", rec.Code, calls)
	}
	var out struct {
		IPv4  string `json:"ipv4"`
		IPv6  string `json:"ipv6"`
		Hosts int
	}
	rec := v.post(t, "/api/ip/recheck", nil, v.admin)
	decodeInto(t, rec, &out)
	if rec.Code != 200 || calls != 2 || out.IPv4 != "203.0.113.9" || out.IPv6 != "2001:db8::9" || out.Hosts != 1 {
		t.Fatalf("recheck = %d %s calls=%d", rec.Code, rec.Body, calls)
	}
	if rec := v.post(t, "/api/ip/recheck", nil, v.admin); rec.Code != 429 {
		t.Errorf("second recheck = %d", rec.Code)
	}
	if rec := do(t, v.h, "POST", "/api/ip/recheck", nil); rec.Code != 401 {
		t.Errorf("anonymous = %d", rec.Code)
	}
}

func TestRecheckReportsDetectionFailure(t *testing.T) {
	v := newDNSEnv(t) // the default test detector fails
	rec := v.post(t, "/api/ip/recheck", nil, v.admin)
	if rec.Code != 502 {
		t.Errorf("recheck with no detector = %d %s", rec.Code, rec.Body)
	}
}

func TestBulkDeleteHosts(t *testing.T) {
	v := newDNSEnv(t)
	a := v.hostFor(t, "a.example.com", "push", v.admin)
	b := v.hostFor(t, "b.example.com", "push", v.admin)
	v.hostFor(t, "c.example.com", "push", v.admin)
	for name, body := range map[string]any{"empty": map[string]any{"ids": []int64{}}, "too many": map[string]any{"ids": make([]int64, maxBulk+1)}} {
		if rec := v.post(t, "/api/hosts/bulk-delete", body, v.admin); rec.Code != 400 {
			t.Errorf("%s = %d", name, rec.Code)
		}
	}
	var out struct{ Deleted, Requested int }
	rec := v.post(t, "/api/hosts/bulk-delete", map[string]any{"ids": []int64{a, b, 99999}}, v.admin)
	decodeInto(t, rec, &out)
	if rec.Code != 200 || out.Deleted != 2 || out.Requested != 3 {
		t.Fatalf("bulk delete = %d %+v", rec.Code, out)
	}
	var list []hostJSON
	decodeList(t, do(t, v.h, "GET", "/api/hosts", nil, v.admin), &list)
	if len(list) != 1 || list[0].Name != "c.example.com" {
		t.Errorf("remaining = %+v", list)
	}
}
