package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/secrets"
)

type auditPage struct {
	Items []auditJSON
	Total int
}

func (v *dnsEnv) audit(t *testing.T, c *http.Cookie, qs string) auditPage {
	t.Helper()
	if !strings.Contains(qs, "size=") {
		qs = "size=100&" + qs
	}
	rec := do(t, v.h, "GET", "/api/audit?"+qs, nil, c)
	if rec.Code != 200 {
		t.Fatalf("GET /api/audit?%s = %d %s", qs, rec.Code, rec.Body)
	}
	var p auditPage
	decodeInto(t, rec, &p)
	return p
}

func (v *dnsEnv) auditAt(t *testing.T, c *http.Cookie, path string) auditPage {
	t.Helper()
	var p auditPage
	decodeInto(t, do(t, v.h, "GET", path+"?size=100", nil, c), &p)
	return p
}

func actions(p auditPage) []string {
	out := make([]string, len(p.Items))
	for i, a := range p.Items {
		out[i] = a.Action
	}
	return out
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestSignInsAreLoggedWithoutSecrets(t *testing.T) {
	v := newDNSEnv(t)
	do(t, v.h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": "wrong-password-xyz"})
	do(t, v.h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": "correct horse battery"})
	p := v.audit(t, v.admin, "")
	a := actions(p)
	if !has(a, "auth.login") || !has(a, "auth.login_failed") || !has(a, "setup.complete") {
		t.Fatalf("actions = %v", a)
	}
	body := do(t, v.h, "GET", "/api/audit", nil, v.admin).Body.String()
	if strings.Contains(body, "wrong-password-xyz") || strings.Contains(body, "correct horse battery") {
		t.Fatal("a password reached the log")
	}
	for _, e := range p.Items {
		if e.Action == "auth.login_failed" && (e.Actor != "" || e.Target != "arne") {
			t.Fatalf("failed login entry = %+v", e)
		}
		if e.Action == "auth.login" && (e.Actor != "arne" || !strings.Contains(string(e.Detail), "password") || e.IP == "") {
			t.Fatalf("login entry = %+v", e)
		}
	}
}

func TestWhatPeopleChangeIsLoggedAndFailuresAreNot(t *testing.T) {
	e := newShareEnv(t)
	do(t, e.h, "PUT", "/api/settings/instance", map[string]any{"name": "Home", "publicUrl": "https://dns.example.com"}, e.admin)
	do(t, e.h, "PUT", "/api/settings/instance", map[string]any{"name": "", "publicUrl": "nope"}, e.admin) // refused
	do(t, e.h, "DELETE", "/api/hosts/"+itoa(e.host), nil, e.bob)                                          // refused, a viewer
	e.post(t, "/api/hosts/"+itoa(e.host)+"/tokens", map[string]string{"label": "r"}, e.carl)
	do(t, e.h, "DELETE", "/api/hosts/"+itoa(e.host), nil, e.admin)

	p := e.audit(t, e.admin, "")
	a := actions(p)
	for _, want := range []string{"host.create", "host.share", "host.token_create", "host.delete", "settings.instance", "user.create", "credential.create"} {
		if !has(a, want) {
			t.Errorf("no %s in %v", want, a)
		}
	}
	n := 0
	for _, x := range a {
		if x == "settings.instance" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("settings.instance logged %d times, want 1 (the refused change must not count)", n)
	}
	if got := actions(e.audit(t, e.admin, "q=action:host.delete")); len(got) != 1 {
		t.Errorf("only the owner's delete went through: %v", got)
	}
	// Details say what happened, without secrets.
	for _, x := range p.Items {
		if x.Action == "host.share" && !strings.Contains(string(x.Detail), `"with":"`) {
			t.Errorf("share detail = %s", x.Detail)
		}
		if x.Action == "host.token_create" && strings.Count(string(x.Detail), ".") > 0 && len(string(x.Detail)) > 200 {
			t.Errorf("token detail is too long to be only a prefix: %s", x.Detail)
		}
	}
}

func TestAuditSearchAndFilters(t *testing.T) {
	e := newShareEnv(t)
	if got := e.audit(t, e.admin, "q=action:host"); len(got.Items) < 3 {
		t.Fatalf("action:host = %v", actions(got))
	}
	for _, a := range actions(e.audit(t, e.admin, "q=action:host")) {
		if !strings.HasPrefix(a, "host.") {
			t.Fatalf("action:host matched %s", a)
		}
	}
	if got := e.audit(t, e.admin, "q=action:host.share"); got.Total != 2 {
		t.Fatalf("action:host.share = %d, want 2 (bob and carl)", got.Total)
	}
	if got := e.audit(t, e.admin, "q=actor:arne+type:credential"); got.Total != 1 {
		t.Fatalf("actor and type = %d", got.Total)
	}
	if got := e.audit(t, e.admin, "q=carl"); got.Total == 0 {
		t.Fatal("a name in the details or target is searchable")
	}
	if got := e.audit(t, e.admin, "q=actor:nobody"); got.Total != 0 {
		t.Fatalf("unknown actor = %d", got.Total)
	}
	old := e.audit(t, e.admin, "sort=oldest")
	if old.Items[0].ID > old.Items[len(old.Items)-1].ID {
		t.Fatal("oldest first")
	}
	if p := e.audit(t, e.admin, "size=3&page=2"); len(p.Items) != 3 || p.Total < 6 {
		t.Fatalf("paging: %d items of %d", len(p.Items), p.Total)
	}
}

func TestPeopleSeeTheirOwnAccountActivityOnlyAndHostHistoryNeedsAccess(t *testing.T) {
	e := newShareEnv(t)
	// bob's own events: only his sign-ins and security changes, nothing the admin did.
	bobLog := e.audit(t, e.bob, "")
	for _, a := range bobLog.Items {
		if !strings.HasPrefix(a.Action, "auth.") || a.Actor != "bob" {
			t.Fatalf("bob sees someone else's or a non-account entry: %+v", a)
		}
	}
	if len(bobLog.Items) == 0 {
		t.Fatal("bob's own sign-in is missing")
	}
	// An admin asking for /api/audit/mine gets the same narrow view.
	for _, a := range e.auditAt(t, e.admin, "/api/audit/mine").Items {
		if a.Actor != "arne" || !strings.HasPrefix(a.Action, "auth.") {
			t.Fatalf("admin's own view: %+v", a)
		}
	}
	// A normal user cannot export the log or change retention.
	if rec := do(t, e.h, "GET", "/api/audit/export", nil, e.bob); rec.Code != 403 {
		t.Fatalf("export as a user = %d", rec.Code)
	}
	if rec := do(t, e.h, "PUT", "/api/settings/audit", map[string]int{"keepDays": 90}, e.bob); rec.Code != 403 {
		t.Fatalf("retention as a user = %d", rec.Code)
	}

	// Host history: owner, editor and viewer yes; a stranger sees nothing.
	path := "/api/hosts/" + itoa(e.host) + "/audit"
	for who, want := range map[*http.Cookie]int{e.admin: 200, e.carl: 200, e.bob: 200, e.dave: 404} {
		if rec := do(t, e.h, "GET", path, nil, who); rec.Code != want {
			t.Fatalf("host history = %d, want %d", rec.Code, want)
		}
	}
	var p auditPage
	decodeInto(t, do(t, e.h, "GET", path, nil, e.bob), &p)
	a := actions(p)
	if !has(a, "host.create") || !has(a, "host.share") {
		t.Fatalf("history = %v", a)
	}
	for _, x := range p.Items {
		if x.HostID != e.host {
			t.Fatalf("an entry of another host: %+v", x)
		}
	}
}

func TestExportIsCSVAndFormulasStayText(t *testing.T) {
	v := newDNSEnv(t)
	v.post(t, "/api/providers", map[string]any{"kind": "cloudflare", "name": "=HYPERLINK(1)", "credentials": map[string]string{"apiToken": "t"}}, v.admin)
	rec := do(t, v.h, "GET", "/api/audit/export?q=action:credential", nil, v.admin)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(rec.Header().Get("Content-Disposition"), "krondns-audit-") {
		t.Fatalf("export = %d %v", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, "time,actor,action,target type,target,details,ip\n") {
		t.Fatalf("header = %q", strings.SplitN(body, "\n", 2)[0])
	}
	if strings.Contains(body, ",=HYPERLINK") || !strings.Contains(body, "'=HYPERLINK") {
		t.Fatalf("a formula must be defused: %s", body)
	}
	if do(t, v.h, "GET", "/api/audit/export", nil).Code != 401 {
		t.Fatal("anonymous export")
	}
}

func TestRetentionRemovesOnlyOldEntries(t *testing.T) {
	v := newDNSEnv(t)
	ctx := context.Background()
	old := time.Now().UTC().AddDate(0, 0, -400).Format(timeFmt)
	if _, err := v.st.DB.ExecContext(ctx, `INSERT INTO audit_log (at, actor, action) VALUES (?, 'x', 'old.thing')`, old); err != nil {
		t.Fatal(err)
	}
	before := v.audit(t, v.admin, "").Total
	n, err := PruneAudit(ctx, v.q, 365)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	if after := v.audit(t, v.admin, "").Total; after != before-1 {
		t.Fatalf("%d -> %d", before, after)
	}
	if n, _ := PruneAudit(ctx, v.q, 0); n != 0 {
		t.Fatal("0 keeps everything")
	}
	for _, c := range []struct {
		body string
		want int
	}{{`{"keepDays":10}`, 422}, {`{"keepDays":4000}`, 422}, {`{"keepDays":90}`, 200}, {`{"keepDays":0}`, 200}} {
		if rec := do(t, v.h, "PUT", "/api/settings/audit", jsonBody(c.body), v.admin); rec.Code != c.want {
			t.Errorf("%s = %d", c.body, rec.Code)
		}
	}
	var cfg auditSettings
	decodeInto(t, do(t, v.h, "GET", "/api/settings/audit", nil, v.admin), &cfg)
	if cfg.KeepDays != 0 {
		t.Fatalf("settings = %+v", cfg)
	}
}

func TestTheSecondFactorAndRecoveryAreNamedInTheLog(t *testing.T) {
	v := newDNSEnv(t)
	secret, codes := v.enrol(t)
	_, out := v.loginRaw(t, "correct horse battery")
	do(t, v.h, "POST", "/api/auth/login/2fa", map[string]string{"ticket": out["ticket"].(string), "code": "000000"})
	_, out = v.loginRaw(t, "correct horse battery")
	do(t, v.h, "POST", "/api/auth/login/2fa", map[string]string{"ticket": out["ticket"].(string), "code": auth.TOTPCode(secret, time.Now().Add(30*time.Second))})
	_, out = v.loginRaw(t, "correct horse battery")
	do(t, v.h, "POST", "/api/auth/login/2fa", map[string]string{"ticket": out["ticket"].(string), "code": codes[0]})
	var methods []string
	for _, e := range v.audit(t, v.admin, "q=action:auth").Items {
		methods = append(methods, string(e.Detail))
	}
	joined := strings.Join(methods, " ")
	if !strings.Contains(joined, "totp") || !strings.Contains(joined, "recovery code") || !strings.Contains(joined, "second factor") {
		t.Fatalf("details = %s", joined)
	}
	if !has(actions(v.audit(t, v.admin, "")), "auth.totp_enabled") {
		t.Fatal("turning two-factor on is logged")
	}
	if strings.Contains(do(t, v.h, "GET", "/api/audit", nil, v.admin).Body.String(), codes[0]) {
		t.Fatal("a recovery code reached the log")
	}
}

func TestCommandLineActionsAreMarked(t *testing.T) {
	v := newDNSEnv(t)
	admin, _ := v.q.GetUserByLogin(t.Context(), "arne")
	box, _ := secrets.NewBox(testKey())
	c := NewLocalClient(Deps{DB: v.st.DB, Q: v.q, Box: box, Gate: auth.NewSetupGate(), Engine: v.eng}, admin)
	if err := c.Do(t.Context(), "POST", "/api/users", map[string]string{"username": "viacli", "password": "a long passphrase", "role": "user"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, e := range v.audit(t, v.admin, "q=action:user.create").Items {
		if e.Target == "viacli" && e.IP == "cli" && e.Actor == "arne" {
			return
		}
	}
	t.Fatal("the entry for a user created from the command line should say cli")
}

func jsonBody(s string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		panic(err)
	}
	return m
}

func TestCheckIntervalSettingIsValidatedAdminOnlyAndLogged(t *testing.T) {
	v := newDNSEnv(t)
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	var d detectSettings
	decodeInto(t, do(t, v.h, "GET", "/api/settings/detect", nil, v.admin), &d)
	if d.Seconds != 60 || d.Default != 60 {
		t.Fatalf("before any choice = %+v", d)
	}
	if rec := do(t, v.h, "PUT", "/api/settings/detect", map[string]int{"seconds": 600}, bob); rec.Code != 403 {
		t.Fatalf("a user changing it = %d", rec.Code)
	}
	for _, n := range []int{1, 9, 31536001, -5} {
		if rec := do(t, v.h, "PUT", "/api/settings/detect", map[string]int{"seconds": n}, v.admin); rec.Code != 422 {
			t.Errorf("%d = %d", n, rec.Code)
		}
	}
	for _, n := range []int{10, 3600, 31536000, 0} {
		rec := do(t, v.h, "PUT", "/api/settings/detect", map[string]int{"seconds": n}, v.admin)
		decodeInto(t, rec, &d)
		if rec.Code != 200 || d.Seconds != n {
			t.Fatalf("%d -> %d %+v", n, rec.Code, d)
		}
	}
	decodeInto(t, do(t, v.h, "GET", "/api/settings/detect", nil, v.admin), &d)
	if d.Seconds != 0 {
		t.Fatalf("manual should stay manual, got %+v", d)
	}
	if got := v.audit(t, v.admin, "q=action:settings.detect"); got.Total != 4 {
		t.Fatalf("logged %d changes, want the 4 that went through", got.Total)
	}
}
