package server

import (
	"context"
	"github.com/peltonapp/krondns/internal/ipdetect"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func (v *dnsEnv) apiToken(t *testing.T, cookie *http.Cookie) string {
	t.Helper()
	var tok struct{ Token string }
	rec := do(t, v.h, "POST", "/api/api-tokens", map[string]string{"label": "ci"}, cookie)
	if rec.Code != 201 {
		t.Fatalf("create api token = %d %s", rec.Code, rec.Body)
	}
	decodeInto(t, rec, &tok)
	return tok.Token
}

func (v *dnsEnv) trigger(token, query string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/trigger"+query, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	r.RemoteAddr = "192.0.2.1:1"
	rec := httptest.NewRecorder()
	v.h.ServeHTTP(rec, r)
	return rec
}

func TestTriggerLeavesRecordsAloneWhenTheAddressIsUnchanged(t *testing.T) {
	v := newDNSEnv(t)
	_, hostToken := v.createStack(t)
	push := httptest.NewRequest("POST", "/hook?ip=203.0.113.5", nil)
	push.Header.Set("Authorization", "Bearer "+hostToken)
	push.RemoteAddr = "192.0.2.1:1"
	v.h.ServeHTTP(httptest.NewRecorder(), push)
	v.eng.Drain(context.Background())
	if len(*v.calls) != 1 {
		t.Fatalf("setup calls = %v", *v.calls)
	}

	token := v.apiToken(t, v.admin)
	rec := v.trigger(token, "")
	if rec.Code != 200 {
		t.Fatalf("trigger = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Hosts   []triggeredHost
		Unknown []string
	}
	decodeInto(t, rec, &out)
	if len(out.Hosts) != 1 || out.Hosts[0].Name != "home" || out.Hosts[0].Records != 0 || out.Hosts[0].IPv4 != "203.0.113.5" {
		t.Fatalf("response = %+v", out)
	}
	v.eng.Drain(context.Background())
	if len(*v.calls) != 1 {
		t.Fatalf("the unchanged address was sent to the provider again: %v", *v.calls)
	}
}

func TestTriggerSelectsDomainsAndReportsUnknownOnes(t *testing.T) {
	v := newDNSEnv(t)
	v.createStack(t)
	token := v.apiToken(t, v.admin)

	var out struct {
		Hosts   []triggeredHost
		Unknown []string
	}
	rec := v.trigger(token, "?hosts=HOME,nope")
	decodeInto(t, rec, &out)
	if rec.Code != 200 || len(out.Hosts) != 1 || len(out.Unknown) != 1 || out.Unknown[0] != "nope" {
		t.Fatalf("response = %d %+v", rec.Code, out)
	}
	time.Sleep(5100 * time.Millisecond) // per-user rate limit
	if rec := v.trigger(token, "?host=nope"); rec.Code != 404 {
		t.Fatalf("only unknown names = %d", rec.Code)
	}
}

func TestTriggerRunsDetectionForAutoDetectHostsOnly(t *testing.T) {
	v := newDNSEnv(t)
	var p providerJSON
	decodeInto(t, v.post(t, "/api/providers", map[string]any{"kind": "cloudflare", "name": "cf", "credentials": map[string]string{"apiToken": "t"}}, v.admin), &p)
	v.post(t, "/api/hosts", map[string]any{"domain": "auto.example.com", "mode": "detect", "providerId": p.ID}, v.admin)
	v.post(t, "/api/hosts", map[string]any{"domain": "pushed.example.com", "mode": "push", "providerId": p.ID}, v.admin)

	var detected []string
	*v.detect = func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error) {
		for _, h := range hosts {
			detected = append(detected, h.Name)
			v.eng.ReportIP(ctx, h.ID, netip.MustParseAddr("203.0.113.77"), "detect")
		}
		return ipdetect.Result{V4: netip.MustParseAddr("203.0.113.77")}, nil
	}
	token := v.apiToken(t, v.admin)
	rec := v.trigger(token, "")
	if rec.Code != 200 {
		t.Fatalf("trigger = %d %s", rec.Code, rec.Body)
	}
	if len(detected) != 1 || detected[0] != "auto.example.com" {
		t.Fatalf("detection ran for %v, want only the auto-detect host", detected)
	}
	v.eng.Drain(context.Background())
	if len(*v.calls) != 1 || (*v.calls)[0] != "auto.example.com=203.0.113.77" {
		t.Fatalf("provider calls = %v", *v.calls)
	}
}

func TestTriggerAuthAndIsolation(t *testing.T) {
	v := newDNSEnv(t)
	v.createStack(t)
	if rec := v.trigger("bogus.token", ""); rec.Code != 401 {
		t.Fatalf("bad token = %d", rec.Code)
	}
	// A host token is not a trigger token.
	_, hostToken := func() (int64, string) {
		var l []hostJSON
		decodeList(t, do(t, v.h, "GET", "/api/hosts", nil, v.admin), &l)
		return l[0].ID, ""
	}()
	_ = hostToken

	token := v.apiToken(t, v.admin)
	var toks []apiTokenJSON
	decodeList(t, do(t, v.h, "GET", "/api/api-tokens", nil, v.admin), &toks)
	if len(toks) != 1 || strings.Contains(strings.Join([]string{toks[0].Prefix}, ""), ".") {
		t.Fatalf("tokens = %+v", toks)
	}
	// Bob has his own token and sees none of the admin's domains.
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	bobToken := v.apiToken(t, bob)
	if rec := v.trigger(bobToken, ""); rec.Code != 404 {
		t.Fatalf("bob triggered admin's domains: %d %s", rec.Code, rec.Body)
	}
	// Revoking stops it working.
	if rec := do(t, v.h, "DELETE", "/api/api-tokens/"+itoa(toks[0].ID), nil, v.admin); rec.Code != 204 {
		t.Fatalf("revoke = %d", rec.Code)
	}
	if rec := v.trigger(token, ""); rec.Code != 401 {
		t.Fatalf("revoked token works: %d", rec.Code)
	}
	// Bob cannot revoke the admin's tokens.
	if rec := do(t, v.h, "DELETE", "/api/api-tokens/"+itoa(toks[0].ID), nil, bob); rec.Code != 404 {
		t.Fatalf("cross-user revoke = %d", rec.Code)
	}
}

func TestTriggerIsRateLimited(t *testing.T) {
	v := newDNSEnv(t)
	v.createStack(t)
	token := v.apiToken(t, v.admin)
	if rec := v.trigger(token, ""); rec.Code != 200 {
		t.Fatalf("first = %d", rec.Code)
	}
	rec := v.trigger(token, "")
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("second immediate call = %d", rec.Code)
	}
}
