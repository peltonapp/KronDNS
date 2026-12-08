package server

import (
	"context"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http/httptest"
	"testing"
)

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

func TestWildcardHost(t *testing.T) {
	v := newDNSEnv(t)
	pid := v.credential(t)

	rec := v.post(t, "/api/hosts", map[string]any{"domain": "*.Lab.Example.com", "mode": "push", "providerId": pid}, v.admin)
	if rec.Code != 201 {
		t.Fatalf("wildcard host = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Host    hostJSON
		Records []recordJSON
		Zone    string
	}
	decodeInto(t, rec, &out)
	if out.Zone != "example.com" || out.Host.Name != "*.lab.example.com" || len(out.Records) != 1 || out.Records[0].Name != "*.lab.example.com" {
		t.Fatalf("response = %+v", out)
	}
	// The wildcard and the plain name are different hosts.
	if rec := v.post(t, "/api/hosts", map[string]any{"domain": "lab.example.com", "mode": "push", "providerId": pid}, v.admin); rec.Code != 201 {
		t.Fatalf("the plain name next to a wildcard = %d %s", rec.Code, rec.Body)
	}
	// A report updates the wildcard record under its own name.
	var tok struct{ Token string }
	decodeInto(t, v.post(t, "/api/hosts/"+itoa(out.Host.ID)+"/tokens", map[string]string{}, v.admin), &tok)
	r := httptest.NewRequest("POST", "/hook?ip=203.0.113.5", nil)
	r.Header.Set("Authorization", "Bearer "+tok.Token)
	r.RemoteAddr = "192.0.2.1:1"
	v.h.ServeHTTP(httptest.NewRecorder(), r)
	if err := v.eng.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(*v.calls) != 1 || (*v.calls)[0] != "*.lab.example.com=203.0.113.5" {
		t.Fatalf("provider calls = %v", *v.calls)
	}
	// A wildcard anywhere else, or on a bare TLD, is not a name.
	for _, bad := range []string{"foo.*.example.com", "*.com", "*example.com", "**.example.com", "*."} {
		if rec := v.post(t, "/api/hosts", map[string]any{"domain": bad, "mode": "push", "providerId": pid}, v.admin); rec.Code != 422 {
			t.Errorf("%q accepted: %d", bad, rec.Code)
		}
	}
	// Records can be wildcards too, but only inside their zone.
	if rec := v.post(t, "/api/records", map[string]any{"hostId": out.Host.ID, "providerId": pid, "zone": "example.com", "name": "*.other.example.com", "type": "AAAA", "ttl": 120}, v.admin); rec.Code != 201 {
		t.Fatalf("wildcard record = %d %s", rec.Code, rec.Body)
	}
	if rec := v.post(t, "/api/records", map[string]any{"hostId": out.Host.ID, "providerId": pid, "zone": "example.com", "name": "*.other.org", "type": "A", "ttl": 120}, v.admin); rec.Code != 422 {
		t.Fatalf("wildcard outside the zone = %d", rec.Code)
	}
}

func TestHostListNamesWhoAddedIt(t *testing.T) {
	v := newDNSEnv(t)
	pid := v.credential(t)
	if rec := v.post(t, "/api/hosts", map[string]any{"domain": "home.example.com", "mode": "push", "providerId": pid}, v.admin); rec.Code != 201 {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	var hosts []hostItemJSON
	decodeList(t, do(t, v.h, "GET", "/api/hosts", nil, v.admin), &hosts)
	if len(hosts) != 1 || hosts[0].Owner == "" || hosts[0].OwnerID == 0 || hosts[0].OwnerAvatar != "initials" {
		t.Fatalf("the owner's own list names them too: %+v", hosts)
	}
	owner := hosts[0]
	if rec := do(t, v.h, "PUT", "/api/hosts/"+itoa(owner.ID)+"/members", map[string]string{"user": "bob", "role": "viewer"}, v.admin); rec.Code != 200 {
		t.Fatalf("share = %d %s", rec.Code, rec.Body)
	}
	decodeList(t, do(t, v.h, "GET", "/api/hosts", nil, bob), &hosts)
	if len(hosts) != 1 || hosts[0].OwnerID != owner.OwnerID || hosts[0].Owner != owner.Owner || hosts[0].Role != "viewer" {
		t.Fatalf("a person it is shared with sees who added it: %+v", hosts)
	}
}
