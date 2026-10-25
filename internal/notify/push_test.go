package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/TRC-Loop/krondns/internal/secrets"
	"github.com/TRC-Loop/krondns/internal/store/db"
)

func kind(t *testing.T, id string) Kind {
	t.Helper()
	k, ok := KindByID(id)
	if !ok {
		t.Fatalf("no kind %s", id)
	}
	return k
}

func TestNtfySendsTitleBodyAndToken(t *testing.T) {
	var got struct{ path, title, auth, body string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.path, got.title, got.auth, got.body = r.URL.Path, r.Header.Get("Title"), r.Header.Get("Authorization"), string(b)
	}))
	defer srv.Close()
	s, err := kind(t, "ntfy").Build(map[string]string{"server": srv.URL + "/", "topic": "my-alerts_1", "token": "tk_abc"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(context.Background(), Message{Subject: "[Home] A domain update failed\r\ninjected: header", Body: "line one\nline two"}); err != nil {
		t.Fatal(err)
	}
	if got.path != "/my-alerts_1" || got.auth != "Bearer tk_abc" || got.body != "line one\nline two" {
		t.Fatalf("request = %+v", got)
	}
	if strings.ContainsAny(got.title, "\r\n") || !strings.HasPrefix(got.title, "[Home] A domain update failed") {
		t.Fatalf("title = %q", got.title)
	}
}

func TestNtfyValidation(t *testing.T) {
	k := kind(t, "ntfy")
	for name, cfg := range map[string]map[string]string{
		"no topic":         {"server": "https://ntfy.example.com"},
		"topic with slash": {"topic": "a/b"},
		"topic too long":   {"topic": strings.Repeat("a", 65)},
		"not a url":        {"server": "ntfy.example.com", "topic": "x"},
		"wrong scheme":     {"server": "ftp://ntfy.example.com", "topic": "x"},
	} {
		if _, err := k.Build(cfg, false); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := k.Build(map[string]string{"topic": "ok-topic"}, false); err != nil {
		t.Errorf("the default server is fine: %v", err)
	}
}

func TestOnlyAdministratorsReachThePrivateNetwork(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close() // listens on 127.0.0.1
	cfg := func() map[string]string { return map[string]string{"server": srv.URL, "topic": "x"} }
	user, _ := kind(t, "ntfy").Build(cfg(), false)
	err := user.Send(context.Background(), Message{Subject: "s", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "private network") {
		t.Fatalf("a normal user reached loopback: %v", err)
	}
	admin, _ := kind(t, "ntfy").Build(cfg(), true)
	if err := admin.Send(context.Background(), Message{Subject: "s", Body: "b"}); err != nil {
		t.Fatalf("an administrator may use a server on their network: %v", err)
	}
}

func TestPublicAddressRules(t *testing.T) {
	for ip, public := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "::1": false, "10.1.2.3": false, "192.168.0.9": false,
		"172.16.5.5": false, "169.254.169.254": false, "0.0.0.0": false, "fc00::1": false, "fe80::1": false, "::ffff:127.0.0.1": false, "224.0.0.1": false,
	} {
		a, err := parseAddr(ip)
		if err != nil {
			t.Fatal(ip, err)
		}
		if publicAddr(a) != public {
			t.Errorf("publicAddr(%s) = %v, want %v", ip, !public, public)
		}
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	hit := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()
	s, _ := kind(t, "ntfy").Build(map[string]string{"server": srv.URL, "topic": "x"}, true)
	if err := s.Send(context.Background(), Message{Subject: "s", Body: "b"}); err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("a redirect must be an error, got %v", err)
	}
	if hit {
		t.Fatal("the redirect was followed")
	}
}

func TestPushoverFormAndErrors(t *testing.T) {
	AllowPrivateForTests = true
	defer func() { AllowPrivateForTests = false }()
	var form url.Values
	status := 200
	body := `{"status":1}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		form = r.PostForm
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	old := PushoverURL
	PushoverURL = srv.URL
	defer func() { PushoverURL = old }()

	user, app := strings.Repeat("u", 30), strings.Repeat("a", 30)
	s, err := kind(t, "pushover").Build(map[string]string{"userKey": user, "appToken": app}, false)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 3000)
	if err := s.Send(context.Background(), Message{Subject: "Subject", Body: long}); err != nil {
		t.Fatal(err)
	}
	if form.Get("user") != user || form.Get("token") != app || form.Get("title") != "Subject" || len([]rune(form.Get("message"))) > 1024 {
		t.Fatalf("form = %v", form)
	}
	status, body = 400, `{"errors":["user identifier is not a valid user, group, or subscribed user key"],"status":0}`
	if err := s.Send(context.Background(), Message{Subject: "s", Body: "b"}); err == nil || !strings.Contains(err.Error(), "not a valid user") {
		t.Fatalf("Pushover's own explanation must be shown: %v", err)
	}
	if _, err := kind(t, "pushover").Build(map[string]string{"userKey": "short", "appToken": app}, false); err == nil {
		t.Fatal("a malformed key is refused up front")
	}
}

func TestAlertsReachPushChannelsAndOneBrokenChannelDoesNotStopTheRest(t *testing.T) {
	e := newEnv(t)
	box, _ := secrets.NewBox("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	e.n.Box = box
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, r.URL.Path+" "+string(b))
	}))
	defer srv.Close()
	ctx := context.Background()
	add := func(kind, name string, cfg map[string]string) {
		raw, _ := json.Marshal(cfg)
		sealed, _ := box.Seal(raw, "notify:"+kind)
		if _, err := e.st.Q.CreateChannel(ctx, db.CreateChannelParams{UserID: e.uid, Kind: kind, Name: name, ConfigEnc: sealed}); err != nil {
			t.Fatal(err)
		}
	}
	add("ntfy", "broken", map[string]string{"server": "http://127.0.0.1:1", "topic": "dead"}) // nothing listens there
	add("ntfy", "phone", map[string]string{"server": srv.URL, "topic": "alerts"})
	e.prefs(t, Prefs{OnFailed: true, Email: false, FlapCount: 3, FlapHours: 24})

	e.feed("job.failed", map[string]any{"name": "home.example.com", "type": "A", "error": "boom"})
	e.n.FlushNow(ctx)
	if len(bodies) != 1 || !strings.HasPrefix(bodies[0], "/alerts ") || !strings.Contains(bodies[0], "home.example.com (A): boom") {
		t.Fatalf("push delivery = %v", bodies)
	}
	if e.mail.count() != 0 {
		t.Fatal("email was switched off, push channels still work")
	}
}

func TestAlertStateSurvivesARestart(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.prefs(t, Prefs{OnFailed: true, Email: true, FlapCount: 3, FlapHours: 24})
	fail := map[string]any{"name": "home.example.com", "type": "A", "error": "boom"}

	e.feed("job.failed", fail)
	e.n.FlushNow(ctx)
	if e.mail.count() != 1 {
		t.Fatalf("first failure: %d mails", e.mail.count())
	}

	// A new process: nothing in memory, the same database.
	again := New(e.st.Q, func(context.Context) string { return "Home" }, EmailChannel{Mail: e.mail})
	again.now = func() time.Time { return e.now.Add(time.Hour) }
	again.Restore(ctx)
	again.handle(ctx, Event{UserID: e.uid, Kind: "job.failed", Payload: fail})
	again.FlushNow(ctx)
	if e.mail.count() != 1 {
		t.Fatalf("the same failure must not be alerted twice across a restart: %d mails", e.mail.count())
	}

	// Once it works again, the next failure is news, restart or not.
	again.handle(ctx, Event{UserID: e.uid, Kind: "record.updated", Payload: map[string]any{"name": "home.example.com", "type": "A"}})
	third := New(e.st.Q, func(context.Context) string { return "Home" }, EmailChannel{Mail: e.mail})
	third.now = again.now
	third.Restore(ctx)
	third.handle(ctx, Event{UserID: e.uid, Kind: "job.failed", Payload: fail})
	third.FlushNow(ctx)
	if e.mail.count() != 2 {
		t.Fatalf("a failure after recovery is new: %d mails", e.mail.count())
	}

	// Old state is forgotten: a month later it alerts again.
	late := New(e.st.Q, func(context.Context) string { return "Home" }, EmailChannel{Mail: e.mail})
	late.now = func() time.Time { return e.now.Add(40 * 24 * time.Hour) }
	late.Restore(ctx)
	late.handle(ctx, Event{UserID: e.uid, Kind: "job.failed", Payload: fail})
	late.FlushNow(ctx)
	if e.mail.count() != 3 {
		t.Fatalf("after the quiet period: %d mails", e.mail.count())
	}
}

func parseAddr(s string) (netip.Addr, error) { return netip.ParseAddr(s) }

func TestEditorsGetTheAlertsOfSharedHostsAndViewersDoNot(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	mk := func(name string) int64 {
		u, err := e.st.Q.CreateUser(ctx, db.CreateUserParams{Username: name, Email: nullStr(name + "@example.com"), DisplayName: name, PasswordHash: "x", Role: "user", AvatarSource: "initials"})
		if err != nil {
			t.Fatal(err)
		}
		if err := Save(ctx, e.st.Q, u.ID, Prefs{OnFailed: true, Email: true, FlapCount: 3, FlapHours: 24}); err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	carl, bob := mk("carl"), mk("bob")
	h, err := e.st.Q.CreateHost(ctx, db.CreateHostParams{UserID: e.uid, Name: "home.example.com", Mode: "push"})
	if err != nil {
		t.Fatal(err)
	}
	e.st.Q.SetMember(ctx, db.SetMemberParams{HostID: h.ID, UserID: carl, Role: "editor"})
	e.st.Q.SetMember(ctx, db.SetMemberParams{HostID: h.ID, UserID: bob, Role: "viewer"})
	e.prefs(t, Prefs{OnFailed: true, Email: true, FlapCount: 3, FlapHours: 24})

	e.feed("job.failed", map[string]any{"name": "home.example.com", "type": "A", "error": "boom", "hostId": h.ID})
	e.n.FlushNow(ctx)
	var to []string
	for _, m := range e.mail.sent {
		to = append(to, m.To)
	}
	if len(to) != 2 || !(contains(to, "arne@example.com") && contains(to, "carl@example.com")) {
		t.Fatalf("alerts went to %v, want the owner and the editor, not the viewer", to)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
