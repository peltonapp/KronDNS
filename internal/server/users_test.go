package server

import (
	"bufio"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
)

func (v *dnsEnv) login(t *testing.T, user, pass string) *http.Cookie {
	t.Helper()
	return cookie(do(t, v.h, "POST", "/api/auth/login", map[string]string{"login": user, "password": pass}), sessionCookie)
}

func (v *dnsEnv) createUser(t *testing.T, name, role string) {
	t.Helper()
	rec := do(t, v.h, "POST", "/api/users", map[string]string{"username": name, "password": "a long passphrase", "role": role}, v.admin)
	if rec.Code != 201 {
		t.Fatalf("create %s = %d %s", name, rec.Code, rec.Body)
	}
}

func TestAdminCreatesUsers(t *testing.T) {
	v := newDNSEnv(t)
	v.createUser(t, "bob", "user")
	if v.login(t, "bob", "a long passphrase") == nil {
		t.Fatal("new user cannot sign in")
	}
	for name, body := range map[string]map[string]string{
		"duplicate": {"username": "BOB", "password": "a long passphrase", "role": "user"},
		"weak":      {"username": "carol", "password": "short", "role": "user"},
		"bad name":  {"username": "Car-ol", "password": "a long passphrase", "role": "user"},
		"bad role":  {"username": "carol", "password": "a long passphrase", "role": "root"},
	} {
		if rec := do(t, v.h, "POST", "/api/users", body, v.admin); rec.Code != 422 {
			t.Errorf("%s accepted: %d", name, rec.Code)
		}
	}
	bob := v.login(t, "bob", "a long passphrase")
	for _, path := range []string{"/api/users", "/api/invites"} {
		if rec := do(t, v.h, "GET", path, nil, bob); rec.Code != 403 {
			t.Errorf("non-admin GET %s = %d", path, rec.Code)
		}
	}
	if rec := do(t, v.h, "POST", "/api/users", map[string]string{"username": "eve", "password": "a long passphrase", "role": "admin"}, bob); rec.Code != 403 {
		t.Fatalf("non-admin created an admin: %d", rec.Code)
	}
}

func TestLastAdminIsProtected(t *testing.T) {
	v := newDNSEnv(t)
	var users []adminUserJSON
	decodeInto(t, do(t, v.h, "GET", "/api/users", nil, v.admin), &users)
	me := users[0]
	if rec := do(t, v.h, "DELETE", "/api/users/"+itoa(me.ID), nil, v.admin); rec.Code != 409 {
		t.Fatalf("deleting yourself = %d", rec.Code)
	}
	if rec := do(t, v.h, "PATCH", "/api/users/"+itoa(me.ID), map[string]string{"role": "user"}, v.admin); rec.Code != 409 {
		t.Fatalf("demoting the only admin = %d", rec.Code)
	}
	v.createUser(t, "second", "admin")
	if rec := do(t, v.h, "PATCH", "/api/users/"+itoa(me.ID), map[string]string{"role": "user"}, v.admin); rec.Code != 204 {
		t.Fatalf("demoting with another admin present = %d", rec.Code)
	}
}

func TestDeletingAUserRemovesTheirData(t *testing.T) {
	v := newDNSEnv(t)
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	if rec := do(t, v.h, "POST", "/api/hosts", map[string]string{"name": "bobs", "mode": "push"}, bob); rec.Code != 201 {
		t.Fatalf("host = %d", rec.Code)
	}
	var users []adminUserJSON
	decodeInto(t, do(t, v.h, "GET", "/api/users", nil, v.admin), &users)
	var bobID int64
	for _, u := range users {
		if u.Username == "bob" {
			bobID = u.ID
		}
	}
	if rec := do(t, v.h, "DELETE", "/api/users/"+itoa(bobID), nil, v.admin); rec.Code != 204 {
		t.Fatalf("delete = %d", rec.Code)
	}
	if do(t, v.h, "GET", "/api/auth/me", nil, bob).Code != 401 {
		t.Fatal("deleted user's session still works")
	}
	if rows, _ := v.q.ListDetectHosts(t.Context()); len(rows) != 0 {
		t.Fatal("unexpected hosts")
	}
	hosts, _ := v.q.ListHosts(t.Context(), bobID)
	if len(hosts) != 0 {
		t.Fatal("the deleted user's hosts survived")
	}
}

func TestInviteFlow(t *testing.T) {
	v := newDNSEnv(t)
	var inv struct {
		ID      int64
		Link    string
		Emailed bool
	}
	rec := do(t, v.h, "POST", "/api/invites", map[string]any{"email": "dana@example.com", "role": "user"}, v.admin)
	decodeInto(t, rec, &inv)
	if rec.Code != 201 || !strings.Contains(inv.Link, "/invite/") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	token := inv.Link[strings.LastIndex(inv.Link, "/")+1:]

	if rec := do(t, v.h, "GET", "/api/invites/not-a-token/check", nil); rec.Code != 404 {
		t.Fatalf("bogus token = %d", rec.Code)
	}
	var check struct{ Email, InstanceName string }
	decodeInto(t, do(t, v.h, "GET", "/api/invites/"+token+"/check", nil), &check)
	if check.Email != "dana@example.com" || check.InstanceName != "Home" {
		t.Fatalf("check = %+v", check)
	}

	// Weak password is rejected without burning the invite.
	if rec := do(t, v.h, "POST", "/api/invites/"+token+"/accept", map[string]string{"username": "dana", "password": "short"}); rec.Code != 422 {
		t.Fatalf("weak = %d", rec.Code)
	}
	// The invite fixes the email, whatever the client sends.
	rec = do(t, v.h, "POST", "/api/invites/"+token+"/accept", map[string]string{"username": "dana", "email": "evil@example.com", "password": "a long passphrase"})
	if rec.Code != 201 {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	var me userJSON
	decodeInto(t, rec, &me)
	if me.Email != "dana@example.com" || me.Role != "user" {
		t.Fatalf("account = %+v", me)
	}
	if c := cookie(rec, sessionCookie); c == nil || do(t, v.h, "GET", "/api/auth/me", nil, c).Code != 200 {
		t.Fatal("accepting an invite should sign the user in")
	}
	// Single use.
	if rec := do(t, v.h, "POST", "/api/invites/"+token+"/accept", map[string]string{"username": "dana2", "password": "a long passphrase"}); rec.Code != 404 {
		t.Fatalf("invite reused: %d", rec.Code)
	}
}

func TestInviteRevokeAndRole(t *testing.T) {
	v := newDNSEnv(t)
	var inv struct {
		ID   int64
		Link string
	}
	decodeInto(t, do(t, v.h, "POST", "/api/invites", map[string]any{"role": "admin"}, v.admin), &inv)
	token := inv.Link[strings.LastIndex(inv.Link, "/")+1:]
	rec := do(t, v.h, "POST", "/api/invites/"+token+"/accept", map[string]string{"username": "adm", "password": "a long passphrase"})
	var me userJSON
	decodeInto(t, rec, &me)
	if me.Role != "admin" {
		t.Fatalf("invite role not applied: %+v", me)
	}

	decodeInto(t, do(t, v.h, "POST", "/api/invites", map[string]any{"role": "user"}, v.admin), &inv)
	if rec := do(t, v.h, "DELETE", "/api/invites/"+itoa(inv.ID), nil, v.admin); rec.Code != 204 {
		t.Fatalf("revoke = %d", rec.Code)
	}
	token = inv.Link[strings.LastIndex(inv.Link, "/")+1:]
	if rec := do(t, v.h, "GET", "/api/invites/"+token+"/check", nil); rec.Code != 404 {
		t.Fatalf("revoked invite still valid: %d", rec.Code)
	}
}

func TestInviteEmailWithoutSMTPStillReturnsLink(t *testing.T) {
	v := newDNSEnv(t)
	var out struct {
		Link       string
		Emailed    bool
		EmailError string
	}
	rec := do(t, v.h, "POST", "/api/invites", map[string]any{"email": "x@example.com", "role": "user", "sendEmail": true}, v.admin)
	decodeInto(t, rec, &out)
	if rec.Code != 201 || out.Link == "" || out.Emailed || out.EmailError == "" {
		t.Fatalf("response = %d %+v", rec.Code, out)
	}
	if rec := do(t, v.h, "POST", "/api/invites", map[string]any{"role": "user", "sendEmail": true}, v.admin); rec.Code != 422 {
		t.Fatalf("send without an address = %d", rec.Code)
	}
}

// A tiny SMTP sink so the invite email can be checked end to end.
func smtpSink(t *testing.T) (port int, got chan string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got = make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		say := func(s string) { c.Write([]byte(s + "\r\n")) }
		say("220 sink")
		var data strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch line = strings.TrimRight(line, "\r\n"); {
			case line == "DATA":
				say("354 go")
				for {
					l, _ := r.ReadString('\n')
					if strings.TrimRight(l, "\r\n") == "." {
						break
					}
					data.WriteString(l)
				}
				say("250 ok")
			case line == "QUIT":
				say("221 bye")
				got <- data.String()
				return
			default:
				say("250 ok")
			}
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, got
}

func TestInviteEmailIsSentThroughConfiguredSMTP(t *testing.T) {
	h, gate := newTestServer(t)
	port, got := smtpSink(t)
	rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": gate.Code()})
	body := validSetup()
	body["smtp"] = map[string]any{"host": "127.0.0.1", "port": port, "security": "none", "from": "noreply@example.com", "username": "", "password": ""}
	rec = do(t, h, "POST", "/api/setup/complete", body, cookie(rec, setupCookie))
	admin := cookie(rec, sessionCookie)
	if admin == nil {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body)
	}
	rec = do(t, h, "POST", "/api/invites", map[string]any{"email": "dana@example.com", "role": "user", "sendEmail": true}, admin)
	var out struct {
		Emailed    bool
		EmailError string
		Link       string
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if !out.Emailed {
		t.Fatalf("email not sent: %+v", out)
	}
	msg := <-got
	if !strings.Contains(msg, "To: dana@example.com") || !strings.Contains(msg, "Subject:") {
		t.Fatalf("message = %s", msg)
	}
}

func TestIPSourceSettings(t *testing.T) {
	v := newDNSEnv(t)
	var got struct {
		STUN, HTTPS []string
		Defaults    ipSources
	}
	decodeInto(t, do(t, v.h, "GET", "/api/settings/ip-sources", nil, v.admin), &got)
	if len(got.HTTPS) == 0 || len(got.Defaults.HTTPS) == 0 {
		t.Fatalf("get = %+v", got)
	}
	ok := ipSources{STUN: []string{}, HTTPS: []string{"https://ip.example.org"}}
	if rec := do(t, v.h, "PUT", "/api/settings/ip-sources", ok, v.admin); rec.Code != 200 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	decodeInto(t, do(t, v.h, "GET", "/api/settings/ip-sources", nil, v.admin), &got)
	if len(got.HTTPS) != 1 || got.HTTPS[0] != "https://ip.example.org" || len(got.STUN) != 0 {
		t.Fatalf("not saved: %+v", got)
	}
	for name, bad := range map[string]ipSources{
		"plain http":  {HTTPS: []string{"http://ip.example.org"}},
		"no https":    {STUN: []string{"stun.example.org:3478"}},
		"bad stun":    {HTTPS: []string{"https://ip.example.org"}, STUN: []string{"no-port"}},
		"credentials": {HTTPS: []string{"https://user:pw@ip.example.org"}},
	} {
		if rec := do(t, v.h, "PUT", "/api/settings/ip-sources", bad, v.admin); rec.Code != 422 {
			t.Errorf("%s accepted: %d", name, rec.Code)
		}
	}
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	if rec := do(t, v.h, "PUT", "/api/settings/ip-sources", ok, bob); rec.Code != 403 {
		t.Fatalf("non-admin put = %d", rec.Code)
	}
}
