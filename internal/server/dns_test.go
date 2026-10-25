package server

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/TRC-Loop/krondns/internal/auth"
	"github.com/TRC-Loop/krondns/internal/engine"
	"github.com/TRC-Loop/krondns/internal/ipdetect"
	"github.com/TRC-Loop/krondns/internal/provider"
	"github.com/TRC-Loop/krondns/internal/secrets"
	"github.com/TRC-Loop/krondns/internal/store"
	"github.com/TRC-Loop/krondns/internal/store/db"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

type fakeUpdater struct {
	calls     *[]string
	verifyErr error
}

func (f fakeUpdater) Update(_ context.Context, r provider.Record, v string) error {
	*f.calls = append(*f.calls, r.Name+"="+v)
	return nil
}
func (f fakeUpdater) Verify(context.Context) error { return f.verifyErr }

func (f fakeUpdater) ResolveZone(_ context.Context, fqdn string) (string, error) {
	if fqdn == "example.com" || strings.HasSuffix(fqdn, ".example.com") {
		return "example.com", nil
	}
	return "", errors.New("no zone contains " + fqdn)
}

type dnsEnv struct {
	h         http.Handler
	eng       *engine.Engine
	q         *db.Queries
	st        *store.Store
	calls     *[]string
	verifyErr *error
	admin     *http.Cookie
	detect    *func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error)
}

func newDNSEnv(t *testing.T) *dnsEnv {
	t.Helper()
	h, gate, st, eng, calls, verifyErr, detect := buildTestServer(t)
	sess := setupAdmin(t, h, gate)
	return &dnsEnv{h: h, eng: eng, q: st.Q, st: st, calls: calls, verifyErr: verifyErr, admin: sess, detect: detect}
}

// buildTestServer is newTestServer with fakes wired into the provider path.
func buildTestServer(t *testing.T) (http.Handler, *auth.SetupGate, *store.Store, *engine.Engine, *[]string, *error, *func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error)) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	box, _ := secrets.NewBox(testKey())
	eng := engine.New(st.DB, st.Q, box)
	calls := &[]string{}
	var verifyErr error
	factory := func(string, json.RawMessage) (provider.Updater, error) {
		return fakeUpdater{calls: calls, verifyErr: verifyErr}, nil
	}
	eng.UseProviderFactory(factory)
	gate2 := auth.NewSetupGate()
	spa := fstest.MapFS{"index.html": {Data: []byte("spa")}}
	detectFn := func(context.Context, []db.Host) (ipdetect.Result, error) {
		return ipdetect.Result{}, errors.New("no detector in this test")
	}
	h := New(spa, Deps{DB: st.DB, Q: st.Q, Box: box, Gate: gate2, Engine: eng, NewProvider: factory,
		Detect: func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error) { return detectFn(ctx, hosts) }})
	return h, gate2, st, eng, calls, &verifyErr, &detectFn
}

func (v *dnsEnv) post(t *testing.T, path string, body any, c *http.Cookie) *httptest.ResponseRecorder {
	return do(t, v.h, "POST", path, body, c)
}

func decodeInto(t *testing.T, rec *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatalf("bad json %q: %v", rec.Body.String(), err)
	}
}

// decodeList reads the items of a paged list response into dst (a pointer to a slice).
func decodeList(t *testing.T, rec *httptest.ResponseRecorder, dst any) {
	t.Helper()
	var page struct {
		Items json.RawMessage `json:"items"`
	}
	decodeInto(t, rec, &page)
	if err := json.Unmarshal(page.Items, dst); err != nil {
		t.Fatalf("bad items %q: %v", page.Items, err)
	}
}

func TestProviderCredentialsVerifiedAndNeverReturned(t *testing.T) {
	v := newDNSEnv(t)
	body := map[string]any{"kind": "cloudflare", "name": "cf", "credentials": map[string]string{"apiToken": "SECRET-TOKEN"}}

	if rec := do(t, v.h, "POST", "/api/providers", body); rec.Code != 401 {
		t.Fatalf("anonymous = %d", rec.Code)
	}
	*v.verifyErr = errors.New("token rejected")
	if rec := v.post(t, "/api/providers", body, v.admin); rec.Code != 422 || !strings.Contains(rec.Body.String(), "token rejected") {
		t.Fatalf("failed verify = %d %s", rec.Code, rec.Body)
	}
	var list []providerJSON
	decodeList(t, do(t, v.h, "GET", "/api/providers", nil, v.admin), &list)
	if len(list) != 0 {
		t.Fatal("unverified credentials were stored")
	}
	*v.verifyErr = nil
	if rec := v.post(t, "/api/providers", body, v.admin); rec.Code != 201 || strings.Contains(rec.Body.String(), "SECRET") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	rec := do(t, v.h, "GET", "/api/providers", nil, v.admin)
	if strings.Contains(rec.Body.String(), "SECRET") || strings.Contains(rec.Body.String(), "credentials") {
		t.Fatalf("credentials leaked in list: %s", rec.Body)
	}
	if rec := v.post(t, "/api/providers", map[string]any{"kind": "cloudflare", "name": "x", "credentials": map[string]string{}}, v.admin); rec.Code != 422 {
		t.Fatalf("missing token = %d", rec.Code)
	}
}

// createStack makes provider, host, token and a record; returns the token.
func (v *dnsEnv) createStack(t *testing.T) (hostID int64, token string) {
	t.Helper()
	var p providerJSON
	decodeInto(t, v.post(t, "/api/providers", map[string]any{"kind": "cloudflare", "name": "cf", "credentials": map[string]string{"apiToken": "t"}}, v.admin), &p)
	var h hostJSON
	decodeInto(t, v.post(t, "/api/hosts", map[string]string{"name": "home", "mode": "push"}, v.admin), &h)
	var tok struct{ Token string }
	rec := v.post(t, "/api/hosts/"+itoa(h.ID)+"/tokens", map[string]string{"label": "router"}, v.admin)
	decodeInto(t, rec, &tok)
	if rec := v.post(t, "/api/records", map[string]any{"hostId": h.ID, "providerId": p.ID, "zone": "Example.com", "name": "Home.Example.com.", "type": "A", "ttl": 120}, v.admin); rec.Code != 201 {
		t.Fatalf("create record = %d %s", rec.Code, rec.Body)
	}
	return h.ID, tok.Token
}

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

func TestWebhookPushUpdatesRecord(t *testing.T) {
	v := newDNSEnv(t)
	hostID, token := v.createStack(t)
	_ = hostID

	if rec := do(t, v.h, "GET", "/hook/bogus.token?ip=203.0.113.5", nil); rec.Code != 401 {
		t.Fatalf("bad token = %d", rec.Code)
	}
	req := func(ip string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/hook?ip="+ip, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.RemoteAddr = "192.0.2.1:1"
		rec := httptest.NewRecorder()
		v.h.ServeHTTP(rec, r)
		return rec
	}
	var out struct {
		Changed bool
		IP      string
	}
	decodeInto(t, req("203.0.113.5"), &out)
	if !out.Changed || out.IP != "203.0.113.5" {
		t.Fatalf("first push = %+v", out)
	}
	decodeInto(t, req("203.0.113.5"), &out)
	if out.Changed {
		t.Fatal("repeat push reported a change")
	}
	if rec := req("127.0.0.1"); rec.Code != 422 {
		t.Fatalf("loopback accepted: %d", rec.Code)
	}
	if err := v.eng.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(*v.calls) != 1 || (*v.calls)[0] != "home.example.com=203.0.113.5" {
		t.Fatalf("provider calls = %v", *v.calls)
	}
	var recs []recordJSON
	decodeInto(t, do(t, v.h, "GET", "/api/records", nil, v.admin), &recs)
	if len(recs) != 1 || recs[0].Status != "ok" || recs[0].AppliedValue != "203.0.113.5" {
		t.Fatalf("records = %+v", recs)
	}
}

func TestDyndns2(t *testing.T) {
	v := newDNSEnv(t)
	_, token := v.createStack(t)
	prefix, secret, _ := strings.Cut(token, ".")
	get := func(user, pass, query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/nic/update?"+query, nil)
		r.SetBasicAuth(user, pass)
		r.RemoteAddr = "192.0.2.1:1"
		rec := httptest.NewRecorder()
		v.h.ServeHTTP(rec, r)
		return rec
	}
	if rec := get(prefix, "wrong", "hostname=home.example.com&myip=203.0.113.7"); rec.Code != 401 || !strings.HasPrefix(rec.Body.String(), "badauth") {
		t.Fatalf("badauth = %d %q", rec.Code, rec.Body)
	}
	if rec := get(prefix, secret, "hostname=other.example.com&myip=203.0.113.7"); !strings.HasPrefix(rec.Body.String(), "nohost") {
		t.Fatalf("nohost = %q", rec.Body)
	}
	if rec := get(prefix, secret, "hostname=home.example.com&myip=203.0.113.7"); rec.Body.String() != "good 203.0.113.7\n" {
		t.Fatalf("good = %q", rec.Body)
	}
	if rec := get(prefix, secret, "hostname=home.example.com&myip=203.0.113.7"); rec.Body.String() != "nochg 203.0.113.7\n" {
		t.Fatalf("nochg = %q", rec.Body)
	}
	// Without myip the caller's address is used.
	if rec := get(prefix, secret, "hostname=home.example.com"); rec.Body.String() != "good 192.0.2.1\n" {
		t.Fatalf("implicit ip = %q", rec.Body)
	}
}

func TestRevokedTokenStopsWorking(t *testing.T) {
	v := newDNSEnv(t)
	hostID, token := v.createStack(t)
	var toks []tokenJSON
	decodeInto(t, do(t, v.h, "GET", "/api/hosts/"+itoa(hostID)+"/tokens", nil, v.admin), &toks)
	if len(toks) != 1 {
		t.Fatalf("tokens = %+v", toks)
	}
	if rec := do(t, v.h, "DELETE", "/api/tokens/"+itoa(toks[0].ID), nil, v.admin); rec.Code != 204 {
		t.Fatalf("revoke = %d", rec.Code)
	}
	if rec := do(t, v.h, "GET", "/hook/"+token+"?ip=203.0.113.5", nil); rec.Code != 401 {
		t.Fatalf("revoked token still works: %d", rec.Code)
	}
}
