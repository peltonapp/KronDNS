package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type cfFake struct {
	t        *testing.T
	records  []map[string]any // current records returned by the list call
	calls    []string
	status   int // forced status for every call when non-zero
	retryHdr string
}

func (f *cfFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Bearer tok" {
		f.t.Errorf("missing bearer token")
	}
	w.Header().Set("Content-Type", "application/json")
	if f.status != 0 {
		if f.retryHdr != "" {
			w.Header().Set("Retry-After", f.retryHdr)
		}
		w.WriteHeader(f.status)
		io.WriteString(w, `{"success":false,"errors":[{"code":1,"message":"nope"}]}`)
		return
	}
	switch {
	case r.URL.Path == "/zones":
		io.WriteString(w, `{"success":true,"result":[{"id":"z1"}]}`)
	case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/dns_records"):
		b, _ := json.Marshal(f.records)
		io.WriteString(w, `{"success":true,"result":`+string(b)+`}`)
	default: // POST / PATCH
		body, _ := io.ReadAll(r.Body)
		f.calls[len(f.calls)-1] += " " + string(body)
		io.WriteString(w, `{"success":true,"result":{}}`)
	}
}

func newCF(t *testing.T, f *cfFake) *cloudflare {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	u, err := New("cloudflare", json.RawMessage(`{"apiToken":"tok"}`))
	if err != nil {
		t.Fatal(err)
	}
	cf := u.(*cloudflare)
	cf.base = srv.URL
	return cf
}

var rec = Record{Zone: "example.com", Name: "home.example.com", Type: "A", TTL: 120}

func TestCloudflareCreates(t *testing.T) {
	f := &cfFake{t: t}
	if err := newCF(t, f).Update(context.Background(), rec, "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	last := f.calls[len(f.calls)-1]
	if !strings.HasPrefix(last, "POST /zones/z1/dns_records ") || !strings.Contains(last, `"content":"203.0.113.5"`) {
		t.Fatalf("unexpected calls: %v", f.calls)
	}
}

func TestCloudflareUpdatesOnlyWhenChanged(t *testing.T) {
	f := &cfFake{t: t, records: []map[string]any{{"id": "r1", "content": "203.0.113.5", "ttl": 120}}}
	cf := newCF(t, f)
	if err := cf.Update(context.Background(), rec, "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "PATCH") || strings.HasPrefix(c, "POST") {
			t.Fatalf("wrote although the record was already correct: %v", f.calls)
		}
	}
	if err := cf.Update(context.Background(), rec, "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	last := f.calls[len(f.calls)-1]
	if !strings.HasPrefix(last, "PATCH /zones/z1/dns_records/r1 ") || strings.Contains(last, "proxied") {
		t.Fatalf("unexpected patch: %s", last)
	}
}

func TestCloudflareErrorClassification(t *testing.T) {
	for _, c := range []struct {
		status    int
		retryable bool
	}{{403, false}, {401, false}, {429, true}, {500, true}, {502, true}} {
		f := &cfFake{t: t, status: c.status, retryHdr: "7"}
		err := newCF(t, f).Update(context.Background(), rec, "203.0.113.5")
		if err == nil {
			t.Fatalf("status %d: expected error", c.status)
		}
		got, after := IsRetryable(err)
		if got != c.retryable {
			t.Errorf("status %d: retryable=%v want %v", c.status, got, c.retryable)
		}
		if c.status == 429 && after.Seconds() != 7 {
			t.Errorf("Retry-After not honoured: %v", after)
		}
	}
}

func TestCloudflareRequiresToken(t *testing.T) {
	if _, err := New("cloudflare", json.RawMessage(`{"apiToken":" "}`)); err == nil {
		t.Fatal("blank token accepted")
	}
	if _, err := New("nope", nil); err == nil {
		t.Fatal("unknown kind accepted")
	}
}
