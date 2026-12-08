package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/peltonapp/krondns/internal/store/db"
)

// shareEnv has an owner (the admin) with one host, and three more accounts: bob views it,
// carl edits it, dave has nothing to do with it.
type shareEnv struct {
	*dnsEnv
	host                  int64
	bob, carl, dave       *http.Cookie
	bobID, carlID, daveID int64
}

func newShareEnv(t *testing.T) *shareEnv {
	t.Helper()
	v := newDNSEnv(t)
	e := &shareEnv{dnsEnv: v}
	e.host = v.hostFor(t, "home.example.com", "push", v.admin)
	mk := func(name string) (*http.Cookie, int64) {
		v.createUser(t, name, "user")
		u, err := v.q.GetUserByLogin(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		return v.login(t, name, "a long passphrase"), u.ID
	}
	e.bob, e.bobID = mk("bob")
	e.carl, e.carlID = mk("carl")
	e.dave, e.daveID = mk("dave")
	e.share(t, "bob", "viewer", 200)
	e.share(t, "carl", "editor", 200)
	return e
}

func (e *shareEnv) share(t *testing.T, who, role string, want int) {
	t.Helper()
	rec := do(t, e.h, "PUT", "/api/hosts/"+itoa(e.host)+"/members", map[string]string{"user": who, "role": role}, e.admin)
	if rec.Code != want {
		t.Fatalf("share %s as %s = %d %s", who, role, rec.Code, rec.Body)
	}
}

func (e *shareEnv) hostsOf(t *testing.T, c *http.Cookie, qs string) []hostItemJSON {
	t.Helper()
	var p struct{ Items []hostItemJSON }
	decodeInto(t, do(t, e.h, "GET", "/api/hosts?"+qs, nil, c), &p)
	return p.Items
}

func TestSharedHostsAppearWithTheRoleAndHideTheCredential(t *testing.T) {
	e := newShareEnv(t)
	owner := e.hostsOf(t, e.admin, "")
	if len(owner) != 1 || owner[0].Role != "owner" || owner[0].Shared != 2 || owner[0].Records[0].Provider == "" {
		t.Fatalf("owner's view = %+v", owner)
	}
	for who, want := range map[string]string{"bob": "viewer", "carl": "editor"} {
		c := map[string]*http.Cookie{"bob": e.bob, "carl": e.carl}[who]
		got := e.hostsOf(t, c, "")
		if len(got) != 1 || got[0].Role != want || got[0].Owner != "Arne" || got[0].Shared != 0 {
			t.Fatalf("%s's view = %+v", who, got)
		}
		if r := got[0].Records[0]; r.Provider != "" || r.ProviderID != 0 {
			t.Fatalf("%s can see which credential the owner uses: %+v", who, r)
		}
	}
	if got := e.hostsOf(t, e.dave, ""); len(got) != 0 {
		t.Fatalf("dave sees %d hosts", len(got))
	}
	if got := e.hostsOf(t, e.bob, "q=role:editor"); len(got) != 0 {
		t.Fatal("role filter: bob is not an editor of anything")
	}
	if got := e.hostsOf(t, e.bob, "q=role:viewer"); len(got) != 1 {
		t.Fatal("role filter: bob views one host")
	}
	if got := e.hostsOf(t, e.admin, "q=role:owner"); len(got) != 1 {
		t.Fatal("role filter: the owner owns one host")
	}
}

func TestViewersLookEditorsUpdateOnlyOwnersDelete(t *testing.T) {
	e := newShareEnv(t)
	id := itoa(e.host)
	// Tokens: editors yes, viewers no, strangers see nothing.
	for who, want := range map[*http.Cookie]int{e.bob: 403, e.carl: 200, e.dave: 404, e.admin: 200} {
		if rec := do(t, e.h, "GET", "/api/hosts/"+id+"/tokens", nil, who); rec.Code != want {
			t.Fatalf("list tokens = %d, want %d", rec.Code, want)
		}
	}
	if rec := e.post(t, "/api/hosts/"+id+"/tokens", map[string]string{"label": "b"}, e.bob); rec.Code != 403 {
		t.Fatalf("a viewer creating a token = %d", rec.Code)
	}
	rec := e.post(t, "/api/hosts/"+id+"/tokens", map[string]string{"label": "carl's"}, e.carl)
	var tok struct{ ID int64 }
	decodeInto(t, rec, &tok)
	if rec.Code != 201 {
		t.Fatalf("an editor creating a token = %d", rec.Code)
	}
	if rec := do(t, e.h, "DELETE", "/api/tokens/"+itoa(tok.ID), nil, e.bob); rec.Code != 403 {
		t.Fatalf("a viewer revoking = %d", rec.Code)
	}
	if rec := do(t, e.h, "DELETE", "/api/tokens/"+itoa(tok.ID), nil, e.dave); rec.Code != 404 {
		t.Fatalf("a stranger revoking = %d", rec.Code)
	}
	if rec := do(t, e.h, "DELETE", "/api/tokens/"+itoa(tok.ID), nil, e.carl); rec.Code != 204 {
		t.Fatalf("an editor revoking = %d", rec.Code)
	}

	// Update now: an editor may, a viewer may not (the host is simply not theirs to update).
	if rec := e.post(t, "/api/hosts/sync", map[string]any{"ids": []int64{e.host}}, e.bob); rec.Code != 404 {
		t.Fatalf("a viewer syncing = %d %s", rec.Code, rec.Body)
	}
	if rec := e.post(t, "/api/hosts/sync", map[string]any{"ids": []int64{e.host}}, e.carl); rec.Code != 200 {
		t.Fatalf("an editor syncing = %d %s", rec.Code, rec.Body)
	}

	// Delete: owner only, and the message says why.
	for _, c := range []*http.Cookie{e.bob, e.carl} {
		if rec := do(t, e.h, "DELETE", "/api/hosts/"+id, nil, c); rec.Code != 403 || !strings.Contains(rec.Body.String(), "access to this host") {
			t.Fatalf("a member deleting = %d %s", rec.Code, rec.Body)
		}
	}
	if rec := do(t, e.h, "DELETE", "/api/hosts/"+id, nil, e.dave); rec.Code != 404 {
		t.Fatalf("a stranger deleting = %d", rec.Code)
	}
	var out struct{ Deleted int }
	decodeInto(t, e.post(t, "/api/hosts/bulk-delete", map[string]any{"ids": []int64{e.host}}, e.carl), &out)
	if out.Deleted != 0 {
		t.Fatal("an editor deleted a host in bulk")
	}
	// Records and sharing belong to the owner too.
	if rec := e.post(t, "/api/records", map[string]any{"hostId": e.host, "providerId": 1, "zone": "example.com", "name": "x.example.com", "type": "A"}, e.carl); rec.Code != 403 {
		t.Fatalf("an editor adding a record = %d", rec.Code)
	}
	if rec := do(t, e.h, "PUT", "/api/hosts/"+id+"/members", map[string]string{"user": "dave", "role": "editor"}, e.carl); rec.Code != 403 {
		t.Fatalf("an editor sharing = %d", rec.Code)
	}
	if rec := do(t, e.h, "DELETE", "/api/hosts/"+id, nil, e.admin); rec.Code != 204 {
		t.Fatalf("the owner deleting = %d", rec.Code)
	}
}

func TestMembersListAndChanges(t *testing.T) {
	e := newShareEnv(t)
	id := "/api/hosts/" + itoa(e.host) + "/members"
	var out struct {
		Role    string
		Members []memberJSON
	}
	decodeInto(t, do(t, e.h, "GET", id, nil, e.bob), &out)
	if out.Role != "viewer" || len(out.Members) != 3 || out.Members[0].Role != "owner" || out.Members[0].Username != "arne" {
		t.Fatalf("members = %+v", out)
	}
	if rec := do(t, e.h, "GET", id, nil, e.dave); rec.Code != 404 {
		t.Fatalf("a stranger listing members = %d", rec.Code)
	}
	for name, body := range map[string]map[string]string{
		"owner as member": {"user": "arne", "role": "viewer"},
		"no such account": {"user": "ghost", "role": "viewer"},
		"bad role":        {"user": "dave", "role": "owner"},
		"empty":           {"user": " ", "role": "viewer"},
	} {
		if rec := do(t, e.h, "PUT", id, body, e.admin); rec.Code != 422 {
			t.Errorf("%s = %d", name, rec.Code)
		}
	}
	// Changing a role replaces it; sharing by email works.
	e.share(t, "bob", "editor", 200)
	if got := e.hostsOf(t, e.bob, ""); got[0].Role != "editor" {
		t.Fatalf("bob after promotion: %+v", got[0])
	}
	do(t, e.h, "PUT", id, map[string]string{"user": "bob", "role": "viewer"}, e.admin)

	// Only the owner removes others; anyone leaves for themselves.
	if rec := do(t, e.h, "DELETE", id+"/"+itoa(e.carlID), nil, e.bob); rec.Code != 403 {
		t.Fatalf("a viewer removing the editor = %d", rec.Code)
	}
	if rec := do(t, e.h, "DELETE", id+"/"+itoa(e.carlID), nil, e.admin); rec.Code != 204 {
		t.Fatalf("the owner removing = %d", rec.Code)
	}
	if got := e.hostsOf(t, e.carl, ""); len(got) != 0 {
		t.Fatal("carl still sees the host")
	}
	if rec := do(t, e.h, "DELETE", id+"/"+itoa(e.bobID), nil, e.bob); rec.Code != 204 {
		t.Fatalf("leaving = %d", rec.Code)
	}
	if rec := do(t, e.h, "DELETE", id+"/"+itoa(e.bobID), nil, e.bob); rec.Code != 404 {
		t.Fatalf("after leaving = %d", rec.Code)
	}
}

func TestSharedHostsCountOnTheDashboardAndInActivity(t *testing.T) {
	e := newShareEnv(t)
	ctx := t.Context()
	insert := func(userID, hostID int64, kind string) {
		_, err := e.q.InsertEvent(ctx, db.InsertEventParams{
			UserID: sql64(userID), HostID: sql64(hostID), Kind: kind,
			Payload: `{"name":"home.example.com","type":"A","value":"203.0.113.9","host":"home.example.com","ip":"203.0.113.9"}`,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	admin, _ := e.q.GetUserByLogin(ctx, "arne")
	insert(admin.ID, e.host, "record.updated")
	insert(admin.ID, e.host, "job.failed")

	var d struct {
		Hosts      int64
		Records    map[string]int64
		Updates24h int64
		Failed24h  int64
	}
	decodeInto(t, do(t, e.h, "GET", "/api/dashboard", nil, e.bob), &d)
	if d.Hosts != 1 || d.Records["total"] != 1 || d.Updates24h != 1 || d.Failed24h != 1 {
		t.Fatalf("bob's dashboard = %+v", d)
	}
	decodeInto(t, do(t, e.h, "GET", "/api/dashboard", nil, e.dave), &d)
	if d.Hosts != 0 || d.Updates24h != 0 {
		t.Fatalf("dave's dashboard = %+v", d)
	}
	var act struct{ Items []activityJSON }
	decodeInto(t, do(t, e.h, "GET", "/api/activity", nil, e.bob), &act)
	if len(act.Items) != 2 {
		t.Fatalf("bob sees %d events of the shared host", len(act.Items))
	}
	decodeInto(t, do(t, e.h, "GET", "/api/activity", nil, e.dave), &act)
	if len(act.Items) != 0 {
		t.Fatalf("dave sees %d events", len(act.Items))
	}
	// After bob leaves, the history leaves with him.
	do(t, e.h, "DELETE", "/api/hosts/"+itoa(e.host)+"/members/"+itoa(e.bobID), nil, e.bob)
	decodeInto(t, do(t, e.h, "GET", "/api/activity", nil, e.bob), &act)
	if len(act.Items) != 0 {
		t.Fatalf("bob still sees %d events after leaving", len(act.Items))
	}
}

func TestDeletingAnAccountRemovesItsShares(t *testing.T) {
	e := newShareEnv(t)
	if _, err := e.q.DeleteUser(t.Context(), e.carlID); err != nil {
		t.Fatal(err)
	}
	var out struct{ Members []memberJSON }
	decodeInto(t, do(t, e.h, "GET", "/api/hosts/"+itoa(e.host)+"/members", nil, e.admin), &out)
	if len(out.Members) != 2 {
		t.Fatalf("members = %+v", out.Members)
	}
}
