package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/peltonapp/krondns/internal/store/db"
)

func (v *dnsEnv) addChannel(t *testing.T, c *http.Cookie, cfg map[string]string) channelJSON {
	t.Helper()
	rec := v.post(t, "/api/notifications/channels", map[string]any{"kind": "ntfy", "name": "Phone", "config": cfg}, c)
	if rec.Code != 201 {
		t.Fatalf("add channel = %d %s", rec.Code, rec.Body)
	}
	var ch channelJSON
	decodeInto(t, rec, &ch)
	return ch
}

func TestChannelsCreateListAndNeverShowSecrets(t *testing.T) {
	v := newDNSEnv(t)
	var kinds []struct {
		ID     string
		Fields []struct{ Key string }
	}
	decodeInto(t, do(t, v.h, "GET", "/api/notifications/kinds", nil, v.admin), &kinds)
	if len(kinds) != 2 || kinds[0].ID != "ntfy" || kinds[1].ID != "pushover" {
		t.Fatalf("kinds = %+v", kinds)
	}
	for name, body := range map[string]map[string]any{
		"unknown kind": {"kind": "carrier-pigeon", "name": "x", "config": map[string]string{}},
		"no name":      {"kind": "ntfy", "name": "  ", "config": map[string]string{"topic": "ok"}},
		"bad topic":    {"kind": "ntfy", "name": "x", "config": map[string]string{"topic": "a b"}},
		"no config":    {"kind": "pushover", "name": "x"},
	} {
		if rec := v.post(t, "/api/notifications/channels", body, v.admin); rec.Code != 422 {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	ch := v.addChannel(t, v.admin, map[string]string{"server": "https://ntfy.example.com", "topic": "alerts", "token": "tk_very_secret"})
	if ch.Summary != "ntfy.example.com/alerts" || ch.Label != "ntfy" {
		t.Fatalf("channel = %+v", ch)
	}
	rec := do(t, v.h, "GET", "/api/notifications/channels", nil, v.admin)
	if strings.Contains(rec.Body.String(), "tk_very_secret") || !strings.Contains(rec.Body.String(), "ntfy.example.com/alerts") {
		t.Fatalf("list = %s", rec.Body)
	}
	// What is stored is sealed, not the plain settings.
	row, err := v.q.GetChannel(t.Context(), dbGetChannel(ch.ID, 1))
	if err != nil || strings.Contains(string(row.ConfigEnc), "tk_very_secret") || strings.Contains(string(row.ConfigEnc), "alerts") {
		t.Fatalf("the stored settings are readable: %v %q", err, row.ConfigEnc)
	}
}

func TestChannelsAreScopedLimitedAndTestable(t *testing.T) {
	v := newDNSEnv(t)
	got := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- r.URL.Path + " " + string(b)
	}))
	defer srv.Close() // on 127.0.0.1

	admin := v.addChannel(t, v.admin, map[string]string{"server": srv.URL, "topic": "alerts"})
	if rec := v.post(t, "/api/notifications/channels/"+itoa(admin.ID)+"/test", nil, v.admin); rec.Code != 200 {
		t.Fatalf("an administrator may test a server on their network: %d %s", rec.Code, rec.Body)
	}
	if msg := <-got; !strings.HasPrefix(msg, "/alerts ") || !strings.Contains(msg, "test alert") {
		t.Fatalf("test message = %q", msg)
	}

	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	if rec := v.post(t, "/api/notifications/channels/"+itoa(admin.ID)+"/test", nil, bob); rec.Code != 404 {
		t.Fatalf("bob testing the admin's channel = %d", rec.Code)
	}
	if rec := do(t, v.h, "DELETE", "/api/notifications/channels/"+itoa(admin.ID), nil, bob); rec.Code != 404 {
		t.Fatalf("bob deleting it = %d", rec.Code)
	}
	var theirs []channelJSON
	decodeInto(t, do(t, v.h, "GET", "/api/notifications/channels", nil, bob), &theirs)
	if len(theirs) != 0 {
		t.Fatalf("bob sees %d of the admin's channels", len(theirs))
	}
	// A normal user may add the same address but the server will not connect to it.
	mine := v.addChannel(t, bob, map[string]string{"server": srv.URL, "topic": "alerts"})
	rec := v.post(t, "/api/notifications/channels/"+itoa(mine.ID)+"/test", nil, bob)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), "private network") {
		t.Fatalf("a normal user reaching loopback = %d %s", rec.Code, rec.Body)
	}
	select {
	case m := <-got:
		t.Fatalf("the server connected anyway: %q", m)
	default:
	}

	for i := 0; i < maxChannels-1; i++ {
		v.addChannel(t, bob, map[string]string{"topic": "t" + itoa(int64(i))})
	}
	if rec := v.post(t, "/api/notifications/channels", map[string]any{"kind": "ntfy", "name": "one too many", "config": map[string]string{"topic": "x"}}, bob); rec.Code != 409 {
		t.Fatalf("over the limit = %d", rec.Code)
	}
	if rec := do(t, v.h, "DELETE", "/api/notifications/channels/"+itoa(mine.ID), nil, bob); rec.Code != 204 {
		t.Fatalf("delete = %d", rec.Code)
	}
}

func dbGetChannel(id, user int64) db.GetChannelParams {
	return db.GetChannelParams{ID: id, UserID: user}
}
