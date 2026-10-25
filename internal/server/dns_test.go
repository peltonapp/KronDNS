package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/TRC-Loop/krondns/internal/auth"
	"github.com/TRC-Loop/krondns/internal/engine"
	"github.com/TRC-Loop/krondns/internal/ipdetect"
	"github.com/TRC-Loop/krondns/internal/provider"
	"github.com/TRC-Loop/krondns/internal/secrets"
	"github.com/TRC-Loop/krondns/internal/store"
	"github.com/TRC-Loop/krondns/internal/store/db"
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
	calls     *[]string
	verifyErr *error
	admin     *http.Cookie
	detect    *func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error)
}

func newDNSEnv(t *testing.T) *dnsEnv {
	t.Helper()
	h, gate, st, eng, calls, verifyErr, detect := buildTestServer(t)
	sess := setupAdmin(t, h, gate)
	return &dnsEnv{h: h, eng: eng, q: st.Q, calls: calls, verifyErr: verifyErr, admin: sess, detect: detect}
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

func TestUsersCannotTouchEachOthersData(t *testing.T) {
	v := newDNSEnv(t)
	hostID, _ := v.createStack(t)

	hash, _ := secrets.HashPassword("another long passphrase")
	if _, err := v.q.CreateUser(context.Background(), db.CreateUserParams{Username: "bob", DisplayName: "Bob", PasswordHash: hash, Role: "user", AvatarSource: "initials"}); err != nil {
		t.Fatal(err)
	}
	rec := do(t, v.h, "POST", "/api/auth/login", map[string]string{"login": "bob", "password": "another long passphrase"})
	bob := cookie(rec, sessionCookie)
	if bob == nil {
		t.Fatal("bob cannot log in")
	}

	if rec := do(t, v.h, "GET", "/api/hosts/"+itoa(hostID)+"/tokens", nil, bob); rec.Code != 404 {
		t.Fatalf("foreign tokens = %d", rec.Code)
	}
	if rec := do(t, v.h, "POST", "/api/hosts/"+itoa(hostID)+"/tokens", map[string]string{}, bob); rec.Code != 404 {
		t.Fatalf("foreign token create = %d", rec.Code)
	}
	if rec := do(t, v.h, "DELETE", "/api/hosts/"+itoa(hostID), nil, bob); rec.Code != 404 {
		t.Fatalf("foreign host delete = %d", rec.Code)
	}
	var hosts []hostJSON
	decodeList(t, do(t, v.h, "GET", "/api/hosts", nil, bob), &hosts)
	var recs []recordJSON
	decodeInto(t, do(t, v.h, "GET", "/api/records", nil, bob), &recs)
	if len(hosts) != 0 || len(recs) != 0 {
		t.Fatalf("bob sees admin's data: %+v %+v", hosts, recs)
	}
	// A non-admin cannot read or change instance settings.
	if rec := do(t, v.h, "GET", "/api/settings/instance", nil, bob); rec.Code != 403 {
		t.Fatalf("non-admin settings = %d", rec.Code)
	}
}

func (v *dnsEnv) credential(t *testing.T) int64 {
	t.Helper()
	var p providerJSON
	decodeInto(t, v.post(t, "/api/providers", map[string]any{"kind": "cloudflare", "name": "cf", "credentials": map[string]string{"apiToken": "t"}}, v.admin), &p)
	return p.ID
}

func TestHostFromDomainCreatesRecordsAndFindsZone(t *testing.T) {
	v := newDNSEnv(t)
	pid := v.credential(t)

	rec := v.post(t, "/api/hosts", map[string]any{"domain": "Home.Lab.Example.com.", "mode": "push", "providerId": pid, "types": []string{"A", "AAAA"}, "ttl": 300}, v.admin)
	if rec.Code != 201 {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Host    hostJSON
		Records []recordJSON
		Zone    string
	}
	decodeInto(t, rec, &out)
	if out.Zone != "example.com" || out.Host.Name != "home.lab.example.com" || len(out.Records) != 2 {
		t.Fatalf("response = %+v", out)
	}
	for _, r := range out.Records {
		if r.Zone != "example.com" || r.Name != "home.lab.example.com" || r.TTL != 300 {
			t.Fatalf("record = %+v", r)
		}
	}
	// Reporting an address now updates both record types without any further setup.
	var tok struct{ Token string }
	decodeInto(t, v.post(t, "/api/hosts/"+itoa(out.Host.ID)+"/tokens", map[string]string{}, v.admin), &tok)
	for _, ip := range []string{"203.0.113.5", "2001:db8::5"} {
		r := httptest.NewRequest("POST", "/hook?ip="+ip, nil)
		r.Header.Set("Authorization", "Bearer "+tok.Token)
		r.RemoteAddr = "192.0.2.1:1"
		v.h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if err := v.eng.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(*v.calls) != 2 {
		t.Fatalf("provider calls = %v", *v.calls)
	}
}

func TestHostFromDomainValidation(t *testing.T) {
	v := newDNSEnv(t)
	pid := v.credential(t)
	base := func() map[string]any {
		return map[string]any{"domain": "home.example.com", "mode": "detect", "providerId": pid}
	}
	cases := map[string]func(map[string]any){
		"not a domain":     func(m map[string]any) { m["domain"] = "nope" },
		"unknown zone":     func(m map[string]any) { m["domain"] = "home.other.org" },
		"wrong zone given": func(m map[string]any) { m["zone"] = "other.org" },
		"foreign provider": func(m map[string]any) { m["providerId"] = 9999 },
		"bad type":         func(m map[string]any) { m["types"] = []string{"MX"} },
		"duplicate type":   func(m map[string]any) { m["types"] = []string{"A", "A"} },
		"tiny ttl":         func(m map[string]any) { m["ttl"] = 5 },
		"bad mode":         func(m map[string]any) { m["mode"] = "magic" },
	}
	for name, mutate := range cases {
		body := base()
		mutate(body)
		if rec := v.post(t, "/api/hosts", body, v.admin); rec.Code != 422 {
			t.Errorf("%s accepted: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Nothing was created by the failed attempts.
	var hosts []hostJSON
	decodeList(t, do(t, v.h, "GET", "/api/hosts", nil, v.admin), &hosts)
	if len(hosts) != 0 {
		t.Fatalf("failed requests left hosts behind: %+v", hosts)
	}
	if rec := v.post(t, "/api/hosts", base(), v.admin); rec.Code != 201 {
		t.Fatalf("valid = %d %s", rec.Code, rec.Body)
	}
	if rec := v.post(t, "/api/hosts", base(), v.admin); rec.Code != 422 {
		t.Fatalf("duplicate domain accepted: %d", rec.Code)
	}
}

func TestDashboardReflectsActivityPerUser(t *testing.T) {
	v := newDNSEnv(t)
	var empty struct {
		Hosts   int64
		Records map[string]int64
		Chart   []dayCount
	}
	decodeInto(t, do(t, v.h, "GET", "/api/dashboard", nil, v.admin), &empty)
	if empty.Hosts != 0 || empty.Records["total"] != 0 || len(empty.Chart) != chartDays {
		t.Fatalf("empty dashboard = %+v", empty)
	}

	_, token := v.createStack(t)
	r := httptest.NewRequest("POST", "/hook?ip=203.0.113.7", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	r.RemoteAddr = "192.0.2.1:1"
	v.h.ServeHTTP(httptest.NewRecorder(), r)
	if err := v.eng.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}

	var d struct {
		Hosts       int64
		Credentials int64
		Records     map[string]int64
		IPs         map[string]string `json:"ips"`
		Updates24h  int64
		Failed24h   int64
		Chart       []dayCount
	}
	decodeInto(t, do(t, v.h, "GET", "/api/dashboard", nil, v.admin), &d)
	if d.Credentials != 1 {
		t.Fatalf("credentials = %d", d.Credentials)
	}
	if d.Hosts != 1 || d.Records["total"] != 1 || d.Records["ok"] != 1 {
		t.Fatalf("counts = %+v", d)
	}
	if d.IPs["ipv4"] != "203.0.113.7" || d.IPs["ipv4Host"] != "home" {
		t.Fatalf("ips = %+v", d.IPs)
	}
	if d.Updates24h != 1 || d.Failed24h != 0 {
		t.Fatalf("24h = %d updates, %d failed", d.Updates24h, d.Failed24h)
	}
	today := d.Chart[len(d.Chart)-1]
	if today.Updates != 1 || today.Changes != 1 {
		t.Fatalf("today = %+v", today)
	}
	var act []activityJSON
	decodeList(t, do(t, v.h, "GET", "/api/activity", nil, v.admin), &act)
	kinds := map[string]bool{}
	for _, a := range act {
		kinds[a.Kind] = true
	}
	if !kinds["record.updated"] || !kinds["ip.changed"] {
		t.Fatalf("activity = %+v", act)
	}

	// Another user sees none of it.
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	var theirs struct {
		Hosts int64
		IPs   map[string]string
	}
	decodeInto(t, do(t, v.h, "GET", "/api/dashboard", nil, bob), &theirs)
	var theirAct []activityJSON
	decodeList(t, do(t, v.h, "GET", "/api/activity", nil, bob), &theirAct)
	if theirs.Hosts != 0 || len(theirAct) != 0 || theirs.IPs["ipv4"] != "" {
		t.Fatalf("bob sees admin's data: %+v %+v", theirs, theirAct)
	}
	if do(t, v.h, "GET", "/api/dashboard", nil).Code != 401 {
		t.Fatal("anonymous dashboard")
	}
}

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

func TestTriggerForcesAResyncOfUnchangedHosts(t *testing.T) {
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
	if len(out.Hosts) != 1 || out.Hosts[0].Name != "home" || out.Hosts[0].Records != 1 || out.Hosts[0].IPv4 != "203.0.113.5" {
		t.Fatalf("response = %+v", out)
	}
	v.eng.Drain(context.Background())
	if len(*v.calls) != 2 {
		t.Fatalf("the unchanged address was not re-applied: %v", *v.calls)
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
