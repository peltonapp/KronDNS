package server

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/store/db"
)

func TestParseSearch(t *testing.T) {
	keys := []string{"mode", "status"}
	cases := []struct {
		in      string
		terms   []string
		filters map[string][]string
	}{
		{"", nil, map[string][]string{}},
		{"home mode:push", []string{"home"}, map[string][]string{"mode": {"push"}}},
		{"MODE:Push status:error status:ok", nil, map[string][]string{"mode": {"push"}, "status": {"error", "ok"}}},
		{`"my host" x`, []string{"my host", "x"}, map[string][]string{}},
		// not a known key, so it is a word: IPv6 addresses and timestamps search normally
		{"2001:db8::1 foo:bar", []string{"2001:db8::1", "foo:bar"}, map[string][]string{}},
		{"mode:", []string{"mode:"}, map[string][]string{}},
	}
	for _, c := range cases {
		terms, filters := parseSearch(c.in, keys)
		if !reflect.DeepEqual(terms, c.terms) || !reflect.DeepEqual(filters, c.filters) {
			t.Errorf("parseSearch(%q) = %q %v, want %q %v", c.in, terms, filters, c.terms, c.filters)
		}
	}
	if terms, _ := parseSearch(strings.Repeat("a ", 100), nil); len(terms) > maxTerms {
		t.Errorf("%d terms, want at most %d", len(terms), maxTerms)
	}
}

type hostPage struct {
	Items []hostItemJSON `json:"items"`
	Total int            `json:"total"`
	Page  int            `json:"page"`
	Size  int            `json:"size"`
}

func listHosts(t *testing.T, v *dnsEnv, qs string) hostPage {
	t.Helper()
	rec := do(t, v.h, "GET", "/api/hosts?"+qs, nil, v.admin)
	if rec.Code != 200 {
		t.Fatalf("GET /api/hosts?%s = %d %s", qs, rec.Code, rec.Body)
	}
	var p hostPage
	decodeInto(t, rec, &p)
	return p
}

func names(p hostPage) []string {
	out := make([]string, len(p.Items))
	for i, h := range p.Items {
		out[i] = h.Name
	}
	return out
}

func TestHostsArePagedOnTheServer(t *testing.T) {
	v := newDNSEnv(t)
	for i := 1; i <= 25; i++ {
		mode := "push"
		if i%5 == 0 {
			mode = "detect"
		}
		v.hostFor(t, fmt.Sprintf("h%02d.example.com", i), mode, v.admin)
	}

	p := listHosts(t, v, "")
	if p.Total != 25 || p.Page != 1 || p.Size != 10 || len(p.Items) != 10 || p.Items[0].Name != "h01.example.com" {
		t.Fatalf("first page: total=%d page=%d size=%d n=%d first=%v", p.Total, p.Page, p.Size, len(p.Items), names(p))
	}
	if len(p.Items[0].Records) != 1 || p.Items[0].Records[0].Provider != "cf-h01.example.com" {
		t.Fatalf("records are embedded with the provider name: %+v", p.Items[0].Records)
	}
	if p = listHosts(t, v, "page=3"); len(p.Items) != 5 || p.Items[4].Name != "h25.example.com" {
		t.Fatalf("last page: %v", names(p))
	}
	// A page past the end answers with the last page, not an empty one.
	if p = listHosts(t, v, "page=99"); p.Page != 3 || len(p.Items) != 5 {
		t.Fatalf("page 99: page=%d n=%d", p.Page, len(p.Items))
	}
	if p = listHosts(t, v, "size=1000"); p.Size != maxPageSize || len(p.Items) != 25 {
		t.Fatalf("size is capped: size=%d n=%d", p.Size, len(p.Items))
	}
	if p = listHosts(t, v, "size=0&page=-4"); p.Size != 10 || p.Page != 1 {
		t.Fatalf("junk paging falls back: size=%d page=%d", p.Size, p.Page)
	}

	// Pages do not overlap or skip.
	seen := map[string]bool{}
	for pg := 1; pg <= 3; pg++ {
		for _, n := range names(listHosts(t, v, fmt.Sprintf("page=%d&size=10&sort=name-desc", pg))) {
			if seen[n] {
				t.Fatalf("%s is on two pages", n)
			}
			seen[n] = true
		}
	}
	if len(seen) != 25 {
		t.Fatalf("pages cover %d hosts, want 25", len(seen))
	}

	// Search: free words, filters, both.
	if p = listHosts(t, v, "q=h1"); p.Total != 10 {
		t.Fatalf("q=h1 matches h10..h19 and h01? got %d: %v", p.Total, names(p))
	}
	if p = listHosts(t, v, "q=mode:detect"); p.Total != 5 {
		t.Fatalf("mode:detect = %d, want 5", p.Total)
	}
	if p = listHosts(t, v, "q=h1+mode:detect"); p.Total != 2 || names(p)[0] != "h10.example.com" || names(p)[1] != "h15.example.com" {
		t.Fatalf("h1 mode:detect = %v", names(p))
	}
	if p = listHosts(t, v, "q=provider:cf-h03.example.com"); p.Total != 1 || p.Items[0].Name != "h03.example.com" {
		t.Fatalf("provider filter = %v", names(p))
	}
	if p = listHosts(t, v, "q=cf-h07"); p.Total != 1 {
		t.Fatalf("a provider name is searchable: %v", names(p))
	}
	if p = listHosts(t, v, "q=mode:nonsense"); p.Total != 0 {
		t.Fatalf("an unknown filter value must match nothing, got %d", p.Total)
	}
	// LIKE wildcards typed by the user are literal.
	if p = listHosts(t, v, "q=%25"); p.Total != 0 {
		t.Fatalf("%% matched %d hosts", p.Total)
	}
	if p = listHosts(t, v, "q=h_1"); p.Total != 0 {
		t.Fatalf("_ matched %d hosts", p.Total)
	}

	// Problems first: an errored record moves its host to the top.
	var id int64
	for _, h := range listHosts(t, v, "q=h20").Items {
		id = h.Records[0].ID
	}
	if err := v.q.SetRecordStatus(t.Context(), db.SetRecordStatusParams{ID: id, Status: "error", LastError: sqlNull("boom")}); err != nil {
		t.Fatal(err)
	}
	if p = listHosts(t, v, "sort=problems"); p.Items[0].Name != "h20.example.com" || p.Items[0].Records[0].LastError != "boom" {
		t.Fatalf("problems first: %v", names(p))
	}
	if p = listHosts(t, v, "q=status:error"); p.Total != 1 {
		t.Fatalf("status:error = %d", p.Total)
	}

	// "Select all" gets every matching id, in list order.
	rec := do(t, v.h, "GET", "/api/hosts?ids=1&q=mode:detect", nil, v.admin)
	var ids idsJSON[int64]
	decodeInto(t, rec, &ids)
	if ids.Total != 5 || len(ids.IDs) != 5 {
		t.Fatalf("ids = %+v", ids)
	}
}

func TestListsAreScopedToTheUser(t *testing.T) {
	v := newDNSEnv(t)
	v.createUser(t, "sam", "user")
	sam := v.login(t, "sam", "a long passphrase")
	v.hostFor(t, "mine.example.com", "push", v.admin)
	v.hostFor(t, "theirs.example.com", "push", sam)

	for _, path := range []string{"/api/hosts", "/api/providers", "/api/hosts?ids=1", "/api/api-tokens", "/api/sessions", "/api/activity"} {
		rec := do(t, v.h, "GET", path, nil, sam)
		if rec.Code != 200 {
			t.Fatalf("%s = %d", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "mine.example.com") || strings.Contains(rec.Body.String(), "cf-mine") {
			t.Fatalf("%s leaks another user's data: %s", path, rec.Body)
		}
	}
	// A search cannot widen the scope either.
	rec := do(t, v.h, "GET", "/api/hosts?q=mine", nil, sam)
	var p hostPage
	decodeInto(t, rec, &p)
	if p.Total != 0 {
		t.Fatalf("search found %d of another user's hosts", p.Total)
	}
	// Admin-only lists stay admin-only.
	if rec := do(t, v.h, "GET", "/api/users?q=a", nil, sam); rec.Code != 403 {
		t.Fatalf("users as a normal user = %d", rec.Code)
	}
}

func TestUserAndTokenSearch(t *testing.T) {
	v := newDNSEnv(t)
	v.createUser(t, "alice", "user")
	v.createUser(t, "bob", "admin")
	for i := 0; i < 12; i++ {
		v.post(t, "/api/api-tokens", map[string]string{"label": fmt.Sprintf("ci-%d", i)}, v.admin)
	}

	var us struct {
		Items []adminUserJSON
		Total int
	}
	decodeInto(t, do(t, v.h, "GET", "/api/users?q=role:admin&sort=name", nil, v.admin), &us)
	if us.Total != 2 {
		t.Fatalf("role:admin = %d, want 2 (the setup admin and bob): %+v", us.Total, us.Items)
	}
	decodeInto(t, do(t, v.h, "GET", "/api/users?q=ali", nil, v.admin), &us)
	if us.Total != 1 || us.Items[0].Username != "alice" {
		t.Fatalf("q=ali: %+v", us.Items)
	}

	var ts struct {
		Items []apiTokenJSON
		Total int
		Page  int
	}
	decodeInto(t, do(t, v.h, "GET", "/api/api-tokens?size=5&page=3", nil, v.admin), &ts)
	if ts.Total != 12 || ts.Page != 3 || len(ts.Items) != 2 {
		t.Fatalf("tokens page 3: %+v", ts)
	}
	decodeInto(t, do(t, v.h, "GET", "/api/api-tokens?q=status:revoked", nil, v.admin), &ts)
	if ts.Total != 0 {
		t.Fatalf("revoked = %d", ts.Total)
	}
	decodeInto(t, do(t, v.h, "GET", "/api/api-tokens?q=ci-1", nil, v.admin), &ts)
	if ts.Total != 3 { // ci-1, ci-10, ci-11
		t.Fatalf("ci-1 = %d", ts.Total)
	}
}

func TestBackupListFiltersSortsAndPages(t *testing.T) {
	var all []backup.Info
	base := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	for i := 0; i < 25; i++ {
		kind := "auto"
		if i%5 == 0 {
			kind = "manual"
		}
		all = append(all, backup.Info{
			Name: fmt.Sprintf("krondns-%02d-%s", i, kind), Kind: kind, Version: "1.0.0",
			CreatedAt: base.Add(time.Duration(i) * 24 * time.Hour), Size: int64(100 + (i*37)%90),
		})
	}
	var s *Server
	req := func(q, sort string, page int) listReq {
		terms, filters := parseSearch(q, []string{"kind"})
		return listReq{Page: page, Size: 10, Sort: sort, Terms: terms, Filters: filters}
	}

	newest := s.filterBackups(all, req("", "newest", 1))
	if len(newest) != 25 || newest[0].Name != "krondns-24-auto" {
		t.Fatalf("newest first: %d, first %s", len(newest), newest[0].Name)
	}
	p := pageSlice(newest, req("", "newest", 3))
	if p.Total != 25 || p.Page != 3 || len(p.Items) != 5 || p.Items[4].Name != "krondns-00-manual" {
		t.Fatalf("page 3: %+v", p)
	}
	if p = pageSlice(newest, req("", "newest", 99)); p.Page != 3 {
		t.Fatalf("a page past the end clamps: %d", p.Page)
	}
	if m := s.filterBackups(all, req("kind:manual", "oldest", 1)); len(m) != 5 || m[0].Name != "krondns-00-manual" {
		t.Fatalf("kind:manual oldest: %d", len(m))
	}
	if m := s.filterBackups(all, req("kind:manual kind:nonsense", "newest", 1)); len(m) != 5 {
		t.Fatalf("several values of one key match any: %d", len(m))
	}
	if m := s.filterBackups(all, req("kind:nonsense", "newest", 1)); len(m) != 0 {
		t.Fatalf("an unknown kind matches nothing: %d", len(m))
	}
	if m := s.filterBackups(all, req("krondns-1", "newest", 1)); len(m) != 10 {
		t.Fatalf("free word: %d", len(m))
	}
	if m := s.filterBackups(all, req("", "largest", 1)); m[0].Size < m[1].Size {
		t.Fatalf("largest first: %d %d", m[0].Size, m[1].Size)
	}
	if empty := pageSlice([]backup.Info{}, req("", "newest", 4)); empty.Page != 1 || empty.Total != 0 || len(empty.Items) != 0 {
		t.Fatalf("empty: %+v", empty)
	}
}
