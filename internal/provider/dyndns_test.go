package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func creds(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func TestStratoSpeaksDyndns2(t *testing.T) {
	var got struct{ user, pass, host, ip, path string }
	answer := "good 203.0.113.7"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.user, got.pass, _ = r.BasicAuth()
		got.host, got.ip, got.path = r.URL.Query().Get("hostname"), r.URL.Query().Get("myip"), r.URL.Path
		w.Write([]byte(answer))
	}))
	defer srv.Close()
	old := StratoBase
	StratoBase = srv.URL + "/nic/update"
	defer func() { StratoBase = old }()

	up, err := New("strato", creds(map[string]string{"username": "example.com", "password": "s3cret"}))
	if err != nil {
		t.Fatal(err)
	}
	rec := Record{Zone: "example.com", Name: "home.example.com", Type: "A", TTL: 120}
	if err := up.Update(context.Background(), rec, "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if got.user != "example.com" || got.pass != "s3cret" || got.host != "home.example.com" || got.ip != "203.0.113.7" || got.path != "/nic/update" {
		t.Fatalf("request = %+v", got)
	}
	answer = "nochg 203.0.113.7"
	if err := up.Update(context.Background(), rec, "203.0.113.7"); err != nil {
		t.Fatalf("nochg is success: %v", err)
	}
	for ans, retry := range map[string]bool{"badauth": false, "nohost": false, "notfqdn": false, "abuse": true, "911": true, "dnserr": true, "what": true} {
		answer = ans
		err := up.Update(context.Background(), rec, "203.0.113.7")
		if err == nil {
			t.Fatalf("%q must be an error", ans)
		}
		if r, _ := IsRetryable(err); r != retry {
			t.Errorf("%q retryable = %v, want %v", ans, r, retry)
		}
	}
	z, err := up.(ZoneResolver).ResolveZone(context.Background(), "a.b.example.com")
	if err != nil || z != "example.com" {
		t.Fatalf("zone = %q %v", z, err)
	}
}

func TestStratoVerifyUsesNoHostName(t *testing.T) {
	var sawHost bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawHost = r.URL.Query().Has("hostname")
		if u, p, _ := r.BasicAuth(); p != "right" {
			_ = u
			w.Write([]byte("badauth"))
			return
		}
		w.Write([]byte("notfqdn"))
	}))
	defer srv.Close()
	old := StratoBase
	StratoBase = srv.URL
	defer func() { StratoBase = old }()
	bad, _ := New("strato", creds(map[string]string{"username": "example.com", "password": "wrong"}))
	if err := bad.Verify(context.Background()); err == nil {
		t.Fatal("a refused password must fail the check")
	}
	good, _ := New("strato", creds(map[string]string{"username": "example.com", "password": "right"}))
	if err := good.Verify(context.Background()); err != nil {
		t.Fatalf("a working login must pass: %v", err)
	}
	if sawHost {
		t.Fatal("the check must not name a host, or it could change a record")
	}
	if _, err := New("strato", creds(map[string]string{"username": "x"})); err == nil {
		t.Fatal("a password is required")
	}
}

func TestNamecheapUpdate(t *testing.T) {
	var q map[string]string
	body := `<?xml version="1.0"?><interface-response><Command>SETDNSHOST</Command><IP>203.0.113.7</IP><ErrCount>0</ErrCount></interface-response>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = map[string]string{}
		for k := range r.URL.Query() {
			q[k] = r.URL.Query().Get(k)
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()
	old := NamecheapBase
	NamecheapBase = srv.URL
	defer func() { NamecheapBase = old }()

	up, err := New("namecheap", creds(map[string]string{"domain": "Example.com", "password": "pw"}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := up.Update(ctx, Record{Zone: "example.com", Name: "home.example.com", Type: "A"}, "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if q["host"] != "home" || q["domain"] != "example.com" || q["password"] != "pw" || q["ip"] != "203.0.113.7" {
		t.Fatalf("query = %v", q)
	}
	if err := up.Update(ctx, Record{Name: "example.com", Type: "A"}, "203.0.113.7"); err != nil || q["host"] != "@" {
		t.Fatalf("the domain itself is @: %v %v", err, q)
	}
	if err := up.Update(ctx, Record{Name: "a.b.example.com", Type: "A"}, "203.0.113.7"); err != nil || q["host"] != "a.b" {
		t.Fatalf("nested name: %v %v", err, q)
	}
	// What cannot work is refused without asking the service.
	q = nil
	if err := up.Update(ctx, Record{Name: "home.example.com", Type: "AAAA"}, "2001:db8::1"); err == nil || q != nil {
		t.Fatalf("AAAA must be refused locally: %v", err)
	}
	if err := up.Update(ctx, Record{Name: "home.other.org", Type: "A"}, "203.0.113.7"); err == nil || q != nil {
		t.Fatalf("a name outside the credential's domain must be refused locally: %v", err)
	}
	body = `<interface-response><ErrCount>1</ErrCount><errors><Err1>Passwords do not match</Err1></errors></interface-response>`
	err = up.Update(ctx, Record{Name: "home.example.com", Type: "A"}, "203.0.113.7")
	if err == nil || !strings.Contains(err.Error(), "Passwords do not match") {
		t.Fatalf("err = %v", err)
	}
	if r, _ := IsRetryable(err); r {
		t.Fatal("a refused password must not be retried")
	}
	body = "<html>oops"
	if err := up.Update(ctx, Record{Name: "home.example.com", Type: "A"}, "203.0.113.7"); err == nil {
		t.Fatal("an unreadable answer is an error")
	} else if r, _ := IsRetryable(err); !r {
		t.Fatal("an unreadable answer is worth retrying")
	}
	if z, err := up.(ZoneResolver).ResolveZone(ctx, "x.example.com"); err != nil || z != "example.com" {
		t.Fatalf("zone = %q %v", z, err)
	}
	if _, err := up.(ZoneResolver).ResolveZone(ctx, "x.other.org"); err == nil {
		t.Fatal("a foreign name has no zone here")
	}
	if err := up.Verify(ctx); err != nil {
		t.Fatalf("verify is local: %v", err)
	}
}

func TestEveryKindHasFieldsAndTheTokenLinkIsWellFormed(t *testing.T) {
	ids := map[string]bool{}
	for _, k := range Kinds() {
		ids[k.ID] = true
		if len(k.Fields) == 0 {
			t.Errorf("%s has no fields", k.ID)
		}
	}
	for _, want := range []string{"cloudflare", "strato", "namecheap"} {
		if !ids[want] {
			t.Errorf("%s is not registered", want)
		}
	}
	k, _ := KindInfo("cloudflare")
	if k.Help == nil || !strings.HasPrefix(k.Help.URL, "https://dash.cloudflare.com/profile/api-tokens?") {
		t.Fatalf("cloudflare help = %+v", k.Help)
	}
	u := k.Help.URL
	// Decoded, the permission list is valid JSON with the two permissions the adapter needs.
	raw := strings.SplitN(strings.SplitN(u, "permissionGroupKeys=", 2)[1], "&", 2)[0]
	dec, _ := urlDecode(raw)
	var perms []struct{ Key, Type string }
	if err := json.Unmarshal([]byte(dec), &perms); err != nil || len(perms) != 2 {
		t.Fatalf("permissions = %q %v", dec, err)
	}
	if perms[0].Key != "zone" || perms[0].Type != "read" || perms[1].Key != "dns" || perms[1].Type != "edit" {
		t.Fatalf("permissions = %+v", perms)
	}
}

func urlDecode(s string) (string, error) { return url.QueryUnescape(s) }

func TestSplitDomains(t *testing.T) {
	got, err := splitDomains(" Example.com, example.org. ;example.com\tfoo.example.net ,,")
	if err != nil || strings.Join(got, "|") != "example.com|example.org|foo.example.net" {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := splitDomains("  "); err != nil || len(got) != 0 {
		t.Fatalf("blank is an empty list: %v, %v", got, err)
	}
	for _, bad := range []string{"example", "exa mple.com,-bad.com", "https://example.com", "a..b.com"} {
		if _, err := splitDomains(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if d, ok := pickDomain([]string{"example.com", "dyn.example.com"}, "a.dyn.example.com"); !ok || d != "dyn.example.com" {
		t.Fatalf("the longest matching domain wins: %q", d)
	}
	if _, ok := pickDomain([]string{"example.com"}, "notexample.com"); ok {
		t.Fatal("a name that merely ends the same way is not inside the domain")
	}
}

func TestNamecheapSeveralDomains(t *testing.T) {
	var q map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = map[string]string{}
		for k := range r.URL.Query() {
			q[k] = r.URL.Query().Get(k)
		}
		w.Write([]byte(`<interface-response><ErrCount>0</ErrCount></interface-response>`))
	}))
	defer srv.Close()
	old := NamecheapBase
	NamecheapBase = srv.URL
	defer func() { NamecheapBase = old }()

	up, err := New("namecheap", creds(map[string]string{"domain": "example.com, example.org", "password": "pw"}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := up.Update(ctx, Record{Name: "home.example.org", Type: "A"}, "203.0.113.7"); err != nil || q["domain"] != "example.org" || q["host"] != "home" {
		t.Fatalf("the second domain must be used for its names: %v %v", err, q)
	}
	if err := up.Update(ctx, Record{Name: "example.com", Type: "A"}, "203.0.113.7"); err != nil || q["domain"] != "example.com" || q["host"] != "@" {
		t.Fatalf("%v %v", err, q)
	}
	if z, err := up.(ZoneResolver).ResolveZone(ctx, "x.example.org"); err != nil || z != "example.org" {
		t.Fatalf("zone = %q %v", z, err)
	}
	q = nil
	err = up.Update(ctx, Record{Name: "home.example.net", Type: "A"}, "203.0.113.7")
	if err == nil || q != nil || !strings.Contains(err.Error(), "example.com, example.org") {
		t.Fatalf("a name outside every listed domain is refused locally, naming the list: %v", err)
	}
	if _, err := New("namecheap", creds(map[string]string{"domain": "example.com, nope", "password": "pw"})); err == nil {
		t.Fatal("a bad entry in the list must be refused when the credential is saved")
	}
}

func TestDyndns2SeveralDomains(t *testing.T) {
	up, err := New("dyndns2", creds(map[string]string{"server": "https://dynupdate.example/nic/update", "username": "u", "password": "p", "domain": "example.com, example.co.uk"}))
	if err != nil {
		t.Fatal(err)
	}
	for fqdn, want := range map[string]string{"home.example.co.uk": "example.co.uk", "a.b.example.com": "example.com", "x.other.org": "other.org"} {
		if z, err := up.(ZoneResolver).ResolveZone(context.Background(), fqdn); err != nil || z != want {
			t.Errorf("%s: zone = %q %v, want %q", fqdn, z, err, want)
		}
	}
	if _, err := New("dyndns2", creds(map[string]string{"server": "https://dynupdate.example/nic/update", "username": "u", "password": "p", "domain": "example.com, bad"})); err == nil {
		t.Fatal("a bad entry in the list must be refused")
	}
}

func TestNamecheapDeclaredUTF16(t *testing.T) {
	// What Namecheap really sends: a UTF-16 declaration on UTF-8 bytes.
	decl := `<?xml version="1.0" encoding="utf-16"?>`
	ok := decl + `<interface-response><Command>SETDNSHOST</Command><IP>203.0.113.7</IP><ErrCount>0</ErrCount><Done>true</Done></interface-response>`
	bad := decl + `<interface-response><ErrCount>1</ErrCount><errors><Err1>Passwords do not match</Err1></errors></interface-response>`
	body := ok
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	old := NamecheapBase
	NamecheapBase = srv.URL
	defer func() { NamecheapBase = old }()

	up, err := New("namecheap", creds(map[string]string{"domain": "example.com", "password": "pw"}))
	if err != nil {
		t.Fatal(err)
	}
	rec := Record{Name: "home.example.com", Type: "A"}
	if err := up.Update(context.Background(), rec, "203.0.113.7"); err != nil {
		t.Fatalf("a UTF-16 declaration on UTF-8 bytes must be readable: %v", err)
	}
	body = bad
	if err := up.Update(context.Background(), rec, "203.0.113.7"); err == nil || !strings.Contains(err.Error(), "Passwords do not match") {
		t.Fatalf("the error must still come through: %v", err)
	}
	// A real UTF-16 answer with a byte order mark, either way round.
	u16 := func(s string, big bool) string {
		out := []byte{0xFF, 0xFE}
		if big {
			out = []byte{0xFE, 0xFF}
		}
		for _, c := range []rune(s) {
			if big {
				out = append(out, byte(c>>8), byte(c))
			} else {
				out = append(out, byte(c), byte(c>>8))
			}
		}
		return string(out)
	}
	for _, big := range []bool{false, true} {
		body = u16(ok, big)
		if err := up.Update(context.Background(), rec, "203.0.113.7"); err != nil {
			t.Fatalf("real UTF-16 (big endian %v): %v", big, err)
		}
	}
	body = "<html>oops"
	if err := up.Update(context.Background(), rec, "203.0.113.7"); err == nil {
		t.Fatal("garbage is still an error")
	}
}
