package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// mock serves a provider API and keeps what it was asked.
type mock struct {
	t      *testing.T
	srv    *httptest.Server
	calls  []string
	bodies []string
	auth   []string
	h      func(w http.ResponseWriter, r *http.Request, body string)
}

func newMock(t *testing.T, h func(w http.ResponseWriter, r *http.Request, body string)) *mock {
	m := &mock{t: t, h: h}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		m.calls = append(m.calls, r.Method+" "+r.URL.RequestURI())
		m.bodies = append(m.bodies, string(b))
		m.auth = append(m.auth, r.Header.Get("Authorization"))
		m.h(w, r, string(b))
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mock) joined() string { return strings.Join(m.calls, "\n") }

func json200(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

var tctx = context.Background()

func mkrec(name, zone, typ string, ttl int) Record {
	return Record{Name: name, Zone: zone, Type: typ, TTL: ttl}
}

func retryable(err error) bool { r, _ := IsRetryable(err); return r }

func TestDigitalOcean(t *testing.T) {
	var records []map[string]any
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch {
		case r.URL.Path == "/domains":
			json200(w, map[string]any{"domains": []map[string]string{{"name": "example.com"}, {"name": "sub.example.com"}, {"name": "other.org"}}})
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/records"):
			json200(w, map[string]any{"domain_records": records})
		case r.Method == "PUT" || r.Method == "POST":
			w.WriteHeader(200)
			w.Write([]byte(`{}`))
		}
	})
	old := DigitalOceanBase
	DigitalOceanBase = m.srv.URL
	defer func() { DigitalOceanBase = old }()
	up, err := New("digitalocean", creds(map[string]string{"token": " tok "}))
	if err != nil {
		t.Fatal(err)
	}
	if z, err := up.(ZoneResolver).ResolveZone(tctx, "a.sub.example.com"); err != nil || z != "sub.example.com" {
		t.Fatalf("the longest zone wins: %q %v", z, err)
	}
	if _, err := up.(ZoneResolver).ResolveZone(tctx, "x.nowhere.net"); err == nil {
		t.Fatal("a name outside the account has no zone")
	}
	if err := up.Verify(tctx); err != nil || m.auth[len(m.auth)-1] != "Bearer tok" {
		t.Fatalf("verify: %v auth %q", err, m.auth[len(m.auth)-1])
	}
	// nothing there yet: create, with the host part as the name
	m.calls, m.bodies = nil, nil
	if err := up.Update(tctx, mkrec("home.example.com", "example.com", "A", 10), "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.joined(), "POST /domains/example.com/records") || !strings.Contains(m.bodies[len(m.bodies)-1], `"name":"home"`) || !strings.Contains(m.bodies[len(m.bodies)-1], `"ttl":30`) {
		t.Fatalf("create: %v %v", m.calls, m.bodies)
	}
	// there: update by id; already right: no write at all
	records = []map[string]any{{"id": 42, "type": "A", "name": "home", "data": "198.51.100.1", "ttl": 120}}
	m.calls = nil
	if err := up.Update(tctx, mkrec("home.example.com", "example.com", "A", 120), "203.0.113.7"); err != nil || !strings.Contains(m.joined(), "PUT /domains/example.com/records/42") {
		t.Fatalf("update: %v %v", err, m.calls)
	}
	records[0]["data"] = "203.0.113.7"
	m.calls = nil
	if err := up.Update(tctx, mkrec("home.example.com", "example.com", "A", 120), "203.0.113.7"); err != nil || strings.Contains(m.joined(), "PUT") || strings.Contains(m.joined(), "POST") {
		t.Fatalf("unchanged must not write: %v", m.calls)
	}
	// the zone apex is "@"
	records = nil
	up.Update(tctx, mkrec("example.com", "example.com", "A", 120), "203.0.113.7")
	if !strings.Contains(m.bodies[len(m.bodies)-1], `"name":"@"`) {
		t.Fatalf("apex body = %s", m.bodies[len(m.bodies)-1])
	}
}

func TestErrorsAreClassified(t *testing.T) {
	status := 401
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		if status == 429 {
			w.Header().Set("Retry-After", "7")
		}
		w.WriteHeader(status)
		w.Write([]byte(`{"message":"the provider says no"}`))
	})
	old := DigitalOceanBase
	DigitalOceanBase = m.srv.URL
	defer func() { DigitalOceanBase = old }()
	up, _ := New("digitalocean", creds(map[string]string{"token": "t"}))
	for code, want := range map[int]bool{401: false, 403: false, 422: false, 429: true, 500: true, 503: true} {
		status = code
		err := up.Verify(tctx)
		if err == nil || retryable(err) != want || !strings.Contains(err.Error(), "the provider says no") {
			t.Errorf("HTTP %d: err=%v retryable=%v want %v", code, err, retryable(err), want)
		}
	}
	status = 429
	if _, after := IsRetryable(up.Verify(tctx)); after.Seconds() != 7 {
		t.Errorf("Retry-After is honoured: %v", after)
	}
}

func TestGandi(t *testing.T) {
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		if r.URL.Path == "/domains" {
			json200(w, []map[string]string{{"fqdn": "example.com"}, {"fqdn": "example.org"}})
			return
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"message":"DNS Record Created"}`))
	})
	old := GandiBase
	GandiBase = m.srv.URL
	defer func() { GandiBase = old }()
	up, err := New("gandi", creds(map[string]string{"token": "pat"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := up.Verify(tctx); err != nil || m.auth[0] != "Bearer pat" {
		t.Fatalf("verify %v %q", err, m.auth)
	}
	if z, _ := up.(ZoneResolver).ResolveZone(tctx, "home.example.org"); z != "example.org" {
		t.Fatalf("zone %q", z)
	}
	m.calls, m.bodies = nil, nil
	if err := up.Update(tctx, mkrec("home.example.com", "example.com", "AAAA", 60), "2001:db8::1"); err != nil {
		t.Fatal(err)
	}
	if m.calls[0] != "PUT /domains/example.com/records/home/AAAA" || m.bodies[0] != `{"rrset_ttl":300,"rrset_values":["2001:db8::1"]}` {
		t.Fatalf("%v %v", m.calls, m.bodies)
	}
	up.Update(tctx, mkrec("example.com", "example.com", "A", 600), "203.0.113.7")
	if m.calls[1] != "PUT /domains/example.com/records/@/A" || !strings.Contains(m.bodies[1], `"rrset_ttl":600`) {
		t.Fatalf("apex: %v %v", m.calls[1], m.bodies[1])
	}
}

func TestDesec(t *testing.T) {
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch {
		case r.URL.Path == "/domains/":
			json200(w, []map[string]any{{"name": "example.dedyn.io", "minimum_ttl": 3600}, {"name": "example.com", "minimum_ttl": 60}})
		case r.URL.Path == "/domains/example.com/":
			json200(w, map[string]any{"name": "example.com", "minimum_ttl": 60})
		case r.URL.Path == "/domains/example.dedyn.io/":
			json200(w, map[string]any{"name": "example.dedyn.io", "minimum_ttl": 3600})
		default:
			json200(w, []any{})
		}
	})
	old := DesecBase
	DesecBase = m.srv.URL
	defer func() { DesecBase = old }()
	up, _ := New("desec", creds(map[string]string{"token": "abc"}))
	if err := up.Verify(tctx); err != nil || m.auth[0] != "Token abc" {
		t.Fatalf("verify %v %q", err, m.auth)
	}
	if z, _ := up.(ZoneResolver).ResolveZone(tctx, "a.example.dedyn.io"); z != "example.dedyn.io" {
		t.Fatalf("zone %q", z)
	}
	m.calls, m.bodies = nil, nil
	if err := up.Update(tctx, mkrec("home.example.dedyn.io", "example.dedyn.io", "A", 120), "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	last := len(m.calls) - 1
	if m.calls[last] != "PATCH /domains/example.dedyn.io/rrsets/" || m.bodies[last] != `[{"records":["203.0.113.7"],"subname":"home","ttl":3600,"type":"A"}]` {
		t.Fatalf("a TTL below the zone's minimum is raised: %v %v", m.calls, m.bodies)
	}
	up.Update(tctx, mkrec("example.com", "example.com", "AAAA", 120), "2001:db8::1")
	last = len(m.calls) - 1
	if !strings.Contains(m.bodies[last], `"subname":""`) || !strings.Contains(m.bodies[last], `"ttl":120`) {
		t.Fatalf("apex has an empty subname and a zone that allows 120: %s", m.bodies[last])
	}
}

func TestPorkbun(t *testing.T) {
	existing := []map[string]string{}
	status, message := "SUCCESS", ""
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		var in map[string]any
		json.Unmarshal([]byte(body), &in)
		if in["apikey"] != "pk" || in["secretapikey"] != "sk" {
			w.WriteHeader(401)
			json200(w, map[string]string{"status": "ERROR", "message": "Invalid API key."})
			return
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/dns/retrieveByNameType/"):
			json200(w, map[string]any{"status": status, "message": message, "records": existing})
		case strings.HasPrefix(r.URL.Path, "/dns/retrieve/example.com"):
			json200(w, map[string]any{"status": "SUCCESS", "records": []any{}})
		case strings.HasPrefix(r.URL.Path, "/dns/retrieve/"):
			json200(w, map[string]any{"status": "ERROR", "message": "Invalid domain."})
		default:
			json200(w, map[string]any{"status": status, "message": message})
		}
	})
	old := PorkbunBase
	PorkbunBase = m.srv.URL
	defer func() { PorkbunBase = old }()
	up, err := New("porkbun", creds(map[string]string{"apiKey": "pk", "secretKey": "sk"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := up.Verify(tctx); err != nil {
		t.Fatal(err)
	}
	bad, _ := New("porkbun", creds(map[string]string{"apiKey": "pk", "secretKey": "nope"}))
	if err := bad.Verify(tctx); err == nil || !strings.Contains(err.Error(), "Invalid API key") || retryable(err) {
		t.Fatalf("a wrong key is final: %v", err)
	}
	if z, err := up.(ZoneResolver).ResolveZone(tctx, "a.b.example.com"); err != nil || z != "example.com" {
		t.Fatalf("zone %q %v", z, err)
	}
	if _, err := up.(ZoneResolver).ResolveZone(tctx, "a.other.net"); err == nil {
		t.Fatal("no domain with API access")
	}
	// create when missing, with the TTL raised to Porkbun's 600
	m.calls, m.bodies = nil, nil
	if err := up.Update(tctx, mkrec("home.example.com", "example.com", "A", 120), "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if m.calls[0] != "POST /dns/retrieveByNameType/example.com/A/home" || m.calls[1] != "POST /dns/create/example.com" || !strings.Contains(m.bodies[1], `"ttl":"600"`) || !strings.Contains(m.bodies[1], `"name":"home"`) {
		t.Fatalf("%v %v", m.calls, m.bodies)
	}
	// present and different: edit; present and right: nothing
	existing = []map[string]string{{"id": "9", "content": "198.51.100.1", "ttl": "600"}}
	m.calls = nil
	up.Update(tctx, mkrec("home.example.com", "example.com", "A", 600), "203.0.113.7")
	if m.calls[1] != "POST /dns/editByNameType/example.com/A/home" {
		t.Fatalf("%v", m.calls)
	}
	existing[0]["content"] = "203.0.113.7"
	m.calls = nil
	up.Update(tctx, mkrec("home.example.com", "example.com", "A", 600), "203.0.113.7")
	if len(m.calls) != 1 {
		t.Fatalf("unchanged must not write: %v", m.calls)
	}
	m.calls = nil
	up.Update(tctx, mkrec("example.com", "example.com", "A", 600), "203.0.113.7")
	if !strings.HasSuffix(m.calls[0], "/example.com/A/") && !strings.Contains(m.calls[0], "/example.com/A/") {
		t.Fatalf("apex has an empty subdomain: %v", m.calls)
	}
	status, message = "ERROR", "Edit error: We were unable to edit the DNS record."
	if err := up.Update(tctx, mkrec("home.example.com", "example.com", "A", 600), "203.0.113.9"); err == nil || !strings.Contains(err.Error(), "unable to edit") {
		t.Fatalf("the provider's message is kept: %v", err)
	}
}

func TestDuckDNS(t *testing.T) {
	answer := "OK\n203.0.113.7\n\nUPDATED"
	var q map[string]string
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		q = map[string]string{}
		for k := range r.URL.Query() {
			q[k] = r.URL.Query().Get(k)
		}
		w.Write([]byte(answer))
	})
	old := DuckDNSBase
	DuckDNSBase = m.srv.URL
	defer func() { DuckDNSBase = old }()
	tok := "01234567-89ab-cdef-0123-456789abcdef"
	up, err := New("duckdns", creds(map[string]string{"token": tok}))
	if err != nil {
		t.Fatal(err)
	}
	if err := up.Update(tctx, mkrec("home.duckdns.org", "duckdns.org", "A", 60), "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if q["domains"] != "home" || q["token"] != tok || q["ip"] != "203.0.113.7" {
		t.Fatalf("query = %v", q)
	}
	m.calls = nil
	for _, r := range []Record{mkrec("home.duckdns.org", "duckdns.org", "AAAA", 60), mkrec("a.b.duckdns.org", "duckdns.org", "A", 60), mkrec("home.example.com", "example.com", "A", 60)} {
		if err := up.Update(tctx, r, "203.0.113.7"); err == nil {
			t.Errorf("%s %s must be refused", r.Name, r.Type)
		}
	}
	if len(m.calls) != 0 {
		t.Fatalf("refused locally, nothing sent: %v", m.calls)
	}
	answer = "KO"
	err = up.Update(tctx, mkrec("home.duckdns.org", "duckdns.org", "A", 60), "203.0.113.7")
	if err == nil || retryable(err) || strings.Contains(err.Error(), tok) {
		t.Fatalf("KO is final and never shows the token: %v", err)
	}
	if z, err := up.(ZoneResolver).ResolveZone(tctx, "home.duckdns.org"); err != nil || z != "duckdns.org" {
		t.Fatalf("zone %q %v", z, err)
	}
	if _, err := New("duckdns", creds(map[string]string{"token": "short"})); err == nil {
		t.Fatal("a malformed token is refused up front")
	}
}

func allowPrivate(t *testing.T) {
	AllowPrivateTargets = true
	t.Cleanup(func() { AllowPrivateTargets = false })
}

func TestGenericDyndns2(t *testing.T) {
	allowPrivate(t)
	var user, pass, host string
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		user, pass, _ = r.BasicAuth()
		host = r.URL.Query().Get("hostname")
		w.Write([]byte("good 203.0.113.7"))
	})
	up, err := New("dyndns2", creds(map[string]string{"server": m.srv.URL + "/nic/update", "username": "me", "password": "key", "domain": "example.co.uk"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := up.Update(tctx, mkrec("home.example.co.uk", "example.co.uk", "A", 60), "203.0.113.7"); err != nil || user != "me" || pass != "key" || host != "home.example.co.uk" {
		t.Fatalf("%v %q %q %q", err, user, pass, host)
	}
	if z, _ := up.(ZoneResolver).ResolveZone(tctx, "a.example.co.uk"); z != "example.co.uk" {
		t.Fatalf("the optional domain settles a two-part suffix: %q", z)
	}
	for _, bad := range []map[string]string{
		{"server": "ftp://x/y", "username": "u", "password": "p"},
		{"server": "not a url", "username": "u", "password": "p"},
		{"server": "https://x/y", "username": "u"},
	} {
		if _, err := New("dyndns2", creds(bad)); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestUserTypedAddressesCannotReachPrivateNetworksUnlessTheOperatorAllows(t *testing.T) {
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) { w.Write([]byte("good 1.2.3.4")) })
	for kind, c := range map[string]map[string]string{
		"dyndns2":   {"server": m.srv.URL, "username": "u", "password": "p"},
		"customurl": {"url": m.srv.URL + "/?ip={ip}"},
	} {
		up, err := New(kind, creds(c))
		if err != nil {
			t.Fatal(err)
		}
		err = up.Update(tctx, mkrec("home.example.com", "example.com", "A", 60), "203.0.113.7")
		if err == nil || !strings.Contains(err.Error(), "private network") {
			t.Errorf("%s reached a loopback server: %v", kind, err)
		}
	}
	if len(m.calls) != 0 {
		t.Fatalf("the server was called: %v", m.calls)
	}
}

func TestCustomURL(t *testing.T) {
	allowPrivate(t)
	code := 200
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) { w.WriteHeader(code) })
	up, err := New("customurl", creds(map[string]string{"url": m.srv.URL + "/u?h={hostname}&ip={ip}&t={type}&key=SECRET", "method": "post"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := up.Update(tctx, mkrec("home.example.com", "example.com", "AAAA", 60), "2001:db8::1"); err != nil {
		t.Fatal(err)
	}
	if m.calls[0] != "POST /u?h=home.example.com&ip=2001%3Adb8%3A%3A1&t=AAAA&key=SECRET" {
		t.Fatalf("call = %s", m.calls[0])
	}
	for c, want := range map[int]bool{401: false, 404: false, 429: true, 502: true} {
		code = c
		err := up.Update(tctx, mkrec("home.example.com", "example.com", "A", 60), "203.0.113.7")
		if err == nil || retryable(err) != want || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("HTTP %d: %v retryable=%v", c, err, retryable(err))
		}
	}
	srvURL := m.srv.URL
	m.srv.Close()
	err = up.Update(tctx, mkrec("home.example.com", "example.com", "A", 60), "203.0.113.7")
	if err == nil || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), srvURL) {
		t.Fatalf("a transport error must not show the address, which holds a key: %v", err)
	}
	for _, bad := range []map[string]string{{"url": "https://x/y"}, {"url": "ftp://x/{ip}"}, {"url": "https://x/{ip}", "method": "DELETE"}, {}} {
		if _, err := New("customurl", creds(bad)); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestOptionalFieldsAreMarked(t *testing.T) {
	k, _ := KindInfo("dyndns2")
	var optional []string
	for _, f := range k.Fields {
		if f.Optional {
			optional = append(optional, f.Key)
		}
	}
	if len(optional) != 1 || optional[0] != "domain" {
		t.Fatalf("optional fields = %v", optional)
	}
	for _, id := range []string{"digitalocean", "gandi", "desec", "porkbun", "duckdns", "dyndns2", "customurl"} {
		if _, ok := KindInfo(id); !ok {
			t.Errorf("%s is not registered", id)
		}
	}
}

func TestIonos(t *testing.T) {
	zones := []map[string]string{{"id": "z-sub", "name": "sub.example.com", "type": "NATIVE"}, {"id": "z1", "name": "example.com", "type": "NATIVE"}}
	var records []map[string]any
	var keys []string
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		keys = append(keys, r.Header.Get("X-API-Key"))
		switch {
		case r.URL.Path == "/zones":
			json200(w, zones)
		case r.Method == "GET" && r.URL.Path == "/zones/z1":
			json200(w, map[string]any{"id": "z1", "name": "example.com", "records": records})
		case r.Method == "PUT" || r.Method == "POST":
			w.WriteHeader(200)
		default:
			w.WriteHeader(404)
		}
	})
	old := IonosBase
	IonosBase = m.srv.URL
	defer func() { IonosBase = old }()
	u, err := New("ionos", json.RawMessage(`{"apiKey":"pre.secret"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Verify(tctx); err != nil {
		t.Fatal(err)
	}
	if z, err := u.(ZoneResolver).ResolveZone(tctx, "home.sub.example.com"); err != nil || z != "sub.example.com" {
		t.Fatalf("zone = %q %v", z, err)
	}
	if _, err := u.(ZoneResolver).ResolveZone(tctx, "x.other.org"); err == nil {
		t.Fatal("a name outside the account was resolved")
	}

	// no record yet: created, with the full name and the shortest TTL IONOS accepts
	m.calls, m.bodies = nil, nil
	if err := u.Update(tctx, mkrec("home.example.com", "example.com", "A", 30), "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.joined(), "GET /zones/z1?recordName=home.example.com&recordType=A") || !strings.Contains(m.joined(), "POST /zones/z1/records") {
		t.Fatalf("calls:\n%s", m.joined())
	}
	last := m.bodies[len(m.bodies)-1]
	if !strings.Contains(last, `"name":"home.example.com"`) || !strings.Contains(last, `"content":"203.0.113.5"`) || !strings.Contains(last, `"ttl":60`) || !strings.HasPrefix(last, "[") {
		t.Fatalf("create body = %s", last)
	}
	for _, k := range keys {
		if k != "pre.secret" {
			t.Fatalf("api key header = %q", k)
		}
	}

	// the record exists and is right: nothing is written
	records = []map[string]any{{"id": "r1", "name": "home.example.com", "type": "A", "content": "203.0.113.5", "ttl": 60, "disabled": false}}
	m.calls = nil
	if err := u.Update(tctx, mkrec("home.example.com", "example.com", "A", 60), "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.joined(), "PUT") || strings.Contains(m.joined(), "POST") {
		t.Fatalf("an up-to-date record was written:\n%s", m.joined())
	}

	// another address: that record is rewritten in place, and a disabled one is switched on again
	m.calls = nil
	if err := u.Update(tctx, mkrec("home.example.com", "example.com", "A", 60), "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.joined(), "PUT /zones/z1/records/r1") {
		t.Fatalf("calls:\n%s", m.joined())
	}
	records[0]["disabled"] = true
	m.calls = nil
	if err := u.Update(tctx, mkrec("home.example.com", "example.com", "A", 60), "203.0.113.5"); err != nil || !strings.Contains(m.joined(), "PUT") {
		t.Fatalf("a disabled record was left off: %v\n%s", err, m.joined())
	}

	// a record of another name that the filter let through is never rewritten
	records = []map[string]any{{"id": "r2", "name": "nas.example.com", "type": "A", "content": "1.1.1.1", "ttl": 60}}
	m.calls = nil
	u.Update(tctx, mkrec("home.example.com", "example.com", "A", 60), "203.0.113.5")
	if strings.Contains(m.joined(), "PUT") {
		t.Fatalf("another record was changed:\n%s", m.joined())
	}

	if _, err := New("ionos", json.RawMessage(`{"apiKey":"nodot"}`)); err == nil {
		t.Fatal("a key without a dot was accepted")
	}
	if _, err := New("ionos", json.RawMessage(`{}`)); err == nil {
		t.Fatal("an empty key was accepted")
	}
}

func TestIonosErrors(t *testing.T) {
	status := 401
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		w.WriteHeader(status)
		w.Write([]byte(`{"message":"invalid key"}`))
	})
	old := IonosBase
	IonosBase = m.srv.URL
	defer func() { IonosBase = old }()
	u, _ := New("ionos", json.RawMessage(`{"apiKey":"pre.secret"}`))
	err := u.Verify(tctx)
	if err == nil || retryable(err) || !strings.Contains(err.Error(), "invalid key") {
		t.Fatalf("401 = %v retry=%v", err, retryable(err))
	}
	status = 503
	if err := u.Verify(tctx); err == nil || !retryable(err) {
		t.Fatalf("503 = %v", err)
	}
}

func TestIonosDDNS(t *testing.T) {
	status := 200
	var got []string
	m := newMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		got = append(got, r.URL.RawQuery)
		w.WriteHeader(status)
	})
	oldAllowed, oldPriv := ionosDDNSAllowed, AllowPrivateTargets
	ionosDDNSAllowed, AllowPrivateTargets = func(*url.URL) bool { return true }, true
	defer func() { ionosDDNSAllowed, AllowPrivateTargets = oldAllowed, oldPriv }()
	creds := func(u string) json.RawMessage { b, _ := json.Marshal(map[string]string{"updateUrl": u}); return b }

	// the address as pasted from a router still carries its placeholders
	u, err := New("ionos-ddns", creds(m.srv.URL+"/dns/v1/dyndns?q=TOKEN&ipv4=<ipaddr>&ipv6=<ip6addr>"))
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Verify(tctx); err != nil || len(m.calls) != 0 {
		t.Fatalf("verify must not call the service: %v %v", err, m.calls)
	}
	if err := u.Update(tctx, mkrec("home.example.com", "example.com", "A", 60), "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	if err := u.Update(tctx, mkrec("home.example.com", "example.com", "AAAA", 60), "2001:db8::5"); err != nil {
		t.Fatal(err)
	}
	if got[0] != "ipv4=203.0.113.5&q=TOKEN" || got[1] != "ipv6=2001%3Adb8%3A%3A5&q=TOKEN" {
		t.Fatalf("queries = %q", got)
	}

	if z, err := u.(ZoneResolver).ResolveZone(tctx, "home.example.com"); err != nil || z != "example.com" {
		t.Fatalf("zone = %q %v", z, err)
	}

	status = 429
	if err := u.Update(tctx, mkrec("a.example.com", "example.com", "A", 60), "203.0.113.5"); err == nil || !retryable(err) {
		t.Fatalf("429 = %v", err)
	}
	status = 403
	err = u.Update(tctx, mkrec("a.example.com", "example.com", "A", 60), "203.0.113.5")
	if err == nil || retryable(err) || strings.Contains(err.Error(), "TOKEN") {
		t.Fatalf("403 = %v", err)
	}

	for name, bad := range map[string]string{"no token": m.srv.URL + "/dns/v1/dyndns", "not a url": "TOKEN", "empty": ""} {
		if _, err := New("ionos-ddns", creds(bad)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestIonosDDNSOnlyCallsIonos(t *testing.T) {
	for _, ok := range []string{"https://ipv4.api.hosting.ionos.com/dns/v1/dyndns?q=abc", "https://api.hosting.ionos.com/dns/v1/dyndns?q=abc"} {
		if _, err := New("ionos-ddns", json.RawMessage(`{"updateUrl":"`+ok+`"}`)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"https://evil.example.com/dns/v1/dyndns?q=abc",
		"https://api.hosting.ionos.com.evil.example/dns/v1/dyndns?q=abc",
		"https://notapi.hosting.ionos.com/dns/v1/dyndns?q=abc",
		"http://ipv4.api.hosting.ionos.com/dns/v1/dyndns?q=abc",
		"https://127.0.0.1/dns/v1/dyndns?q=abc",
	} {
		if _, err := New("ionos-ddns", json.RawMessage(`{"updateUrl":"`+bad+`"}`)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}
