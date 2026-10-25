package server

import (
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
)

// The server-rendered error page is self-contained (inline CSS, no JS, no
// external fonts) so it still renders when the SPA bundle is broken.
var errorTmpl = template.Must(template.New("error").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Code}} · KronDNS</title>
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<style>
:root{--bg:hsl(220 25% 96%);--card:hsl(220 25% 92%);--sec:hsl(220 22% 88%);--text:hsl(220 30% 8%);--muted:hsl(220 12% 38%);--lip:hsl(220 18% 70%);--p:hsl(220 85% 55%)}
@media(prefers-color-scheme:dark){:root{--bg:hsl(220 25% 8%);--card:hsl(220 25% 12%);--sec:hsl(220 22% 16%);--text:hsl(220 20% 94%);--muted:hsl(220 12% 70%);--lip:hsl(220 25% 6%)}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;padding:1.5rem;background:var(--bg);color:var(--text);font-family:system-ui,sans-serif}
.card{max-width:28rem;width:100%;text-align:center;padding:2rem 1.5rem;border-radius:1rem;background:var(--card);box-shadow:inset 0 1px 0 hsl(0 0% 100%/.2),0 5px 0 var(--lip)}
.code{margin:0;font:800 3.5rem ui-monospace,monospace;color:var(--p)}
h1{margin:.25rem 0}p{color:var(--muted);margin:0 0 1.5rem}
a{display:inline-block;padding:.65rem 1.2rem;border-radius:.75rem;color:#fff;font-weight:600;text-decoration:none;background:var(--p);box-shadow:inset 0 1px 0 hsl(0 0% 100%/.25),0 4px 0 hsl(228 70% 33%);transition:transform 80ms,box-shadow 80ms}
a:active{transform:translateY(3px);box-shadow:inset 0 1px 0 hsl(0 0% 100%/.15),0 1px 0 hsl(228 70% 33%)}
</style></head>
<body><main class="card"><p class="code">{{.Code}}</p><h1>{{.Title}}</h1><p>{{.Message}}</p><a href="/">Back to dashboard</a></main></body></html>`))

type errorInfo struct {
	Code    int
	Title   string
	Message string
}

var messages = map[int]errorInfo{
	http.StatusBadRequest:          {Title: "Bad request", Message: "The request could not be understood."},
	http.StatusUnauthorized:        {Title: "Sign in required", Message: "Please sign in to continue."},
	http.StatusForbidden:           {Title: "Forbidden", Message: "You don't have permission to do that."},
	http.StatusNotFound:            {Title: "Not found", Message: "This record doesn't exist in our zone."},
	http.StatusTooManyRequests:     {Title: "Slow down", Message: "Too many requests. Try again shortly."},
	http.StatusInternalServerError: {Title: "Server error", Message: "Something broke on our side. It has been logged."},
	http.StatusBadGateway:          {Title: "Bad gateway", Message: "An upstream service gave an invalid response."},
	http.StatusServiceUnavailable:  {Title: "Unavailable", Message: "KronDNS is starting up or being updated. Try again in a moment."},
}

// writeError renders an HTML page for browsers and JSON for API clients.
func writeError(w http.ResponseWriter, r *http.Request, status int) {
	info, ok := messages[status]
	if !ok {
		info = errorInfo{Title: http.StatusText(status), Message: "Unexpected error."}
	}
	info.Code = status

	if strings.HasPrefix(r.URL.Path, "/api/") || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": info.Title, "message": info.Message, "status": status})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := errorTmpl.Execute(w, info); err != nil {
		slog.Error("render error page", "err", err)
	}
}

// recoverer turns handler panics into the 500 page instead of a dropped connection.
func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				slog.Error("panic", "path", r.URL.Path, "panic", v)
				writeError(w, r, http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
