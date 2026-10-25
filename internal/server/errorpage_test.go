package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestErrorPages(t *testing.T) {
	h := New(fstest.MapFS{"index.html": {Data: []byte("spa")}})

	req := httptest.NewRequest("GET", "/api/nope", nil)
	req.Header.Set("Accept", "text/html")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	// /api/ always answers JSON, even for browsers.
	if rec.Code != 404 || !strings.Contains(rec.Header().Get("Content-Type"), "json") {
		t.Fatalf("api 404 = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept", "text/html")
	writeError(rec, req, http.StatusBadGateway)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), "Bad gateway") {
		t.Fatalf("html 502 = %d", rec.Code)
	}
}

func TestPanicBecomes500(t *testing.T) {
	h := recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 500 {
		t.Fatalf("got %d", rec.Code)
	}
}
