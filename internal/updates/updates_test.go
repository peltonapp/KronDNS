package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func serve(t *testing.T, status int, body string) (*Checker, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != "KronDNS/1.0.0" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "1.0.0"), &hits
}

func TestCheckParsesRelease(t *testing.T) {
	c, _ := serve(t, 200, `{"tag_name":"v1.2.3","html_url":"https://github.com/peltonapp/KronDNS/releases/tag/v1.2.3","body":"Fixes things","published_at":"2026-11-01T10:00:00Z"}`)
	st, err := c.Check(context.Background())
	if err != nil || st.Latest == nil {
		t.Fatalf("Check: %v %+v", err, st)
	}
	r := st.Latest
	if r.Tag != "v1.2.3" || r.Version != "1.2.3" || r.Notes != "Fixes things" || r.URL == "" || r.PublishedAt.Year() != 2026 {
		t.Errorf("release = %+v", r)
	}
	if got := c.State(); got.Latest == nil || got.Err != "" || got.CheckedAt.IsZero() {
		t.Errorf("State = %+v", got)
	}
}

func TestCheckRejectsWhatCannotBeInstalled(t *testing.T) {
	for name, body := range map[string]string{
		"not semver":  `{"tag_name":"nightly"}`,
		"no v prefix": `{"tag_name":"1.2.3"}`,
		"prerelease":  `{"tag_name":"v2.0.0-rc.1","prerelease":true}`,
		"draft":       `{"tag_name":"v2.0.0","draft":true}`,
		"garbage":     `<html>`,
	} {
		c, _ := serve(t, 200, body)
		if _, err := c.Check(context.Background()); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if c.State().Latest != nil {
			t.Errorf("%s: stored a release", name)
		}
	}
}

func TestFailedCheckKeepsEarlierRelease(t *testing.T) {
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"tag_name":"v1.1.0","html_url":"https://example.com/evil"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "1.0.0")
	st, _ := c.Check(context.Background())
	if st.Latest == nil || st.Latest.URL != "" {
		t.Fatalf("first check: %+v (a link outside github.com must be dropped)", st.Latest)
	}
	fail.Store(true)
	st, err := c.Check(context.Background())
	if err == nil || !strings.Contains(err.Error(), "rate limiting") {
		t.Errorf("err = %v", err)
	}
	if st.Latest == nil || st.Latest.Tag != "v1.1.0" || st.Err == "" {
		t.Errorf("state after failure = %+v", st)
	}
}

func TestStatusMessages(t *testing.T) {
	for status, want := range map[int]string{404: "no release", 500: "500", 429: "rate limiting"} {
		c, _ := serve(t, status, ``)
		if _, err := c.Check(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("status %d: err = %v, want %q", status, err, want)
		}
	}
}

func TestNotesTruncated(t *testing.T) {
	c, _ := serve(t, 200, `{"tag_name":"v1.0.1","body":"`+strings.Repeat("x", 10000)+`"}`)
	st, err := c.Check(context.Background())
	if err != nil || len([]rune(st.Latest.Notes)) > maxNotes+1 {
		t.Errorf("notes length %d, err %v", len([]rune(st.Latest.Notes)), err)
	}
}

func TestRunChecksOnlyWhileEnabled(t *testing.T) {
	c, hits := serve(t, 200, `{"tag_name":"v1.0.1"}`)
	var on atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.Run(ctx, func(context.Context) bool { return on.Load() }, 5*time.Millisecond, 10*time.Millisecond)
		close(done)
	}()
	time.Sleep(60 * time.Millisecond)
	if hits.Load() != 0 {
		t.Errorf("checked %d times while disabled", hits.Load())
	}
	on.Store(true)
	time.Sleep(60 * time.Millisecond)
	if hits.Load() == 0 {
		t.Error("never checked once enabled")
	}
	cancel()
	<-done
}
