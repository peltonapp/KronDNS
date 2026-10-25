package server

import (
	"context"
	"net/http/httptest"
	"testing"
)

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
