// Package auth holds the first-run setup gate, sessions and rate limiting.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Unambiguous alphabet (no 0/O, 1/I/L).
const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

const (
	maxCodeAttempts = 5
	setupTokenTTL   = 30 * time.Minute
)

// SetupGate protects the first-run wizard. The code lives only in memory and in
// the log line printed at startup, so whoever can read the logs (the host
// operator) is the only one who can claim a fresh instance.
type SetupGate struct {
	mu       sync.Mutex
	out      io.Writer // where the banner goes (stderr; replaced in tests)
	webURL   string
	code     string
	attempts int
	tokens   map[string]time.Time // setup token -> expiry
}

func NewSetupGate() *SetupGate {
	g := &SetupGate{tokens: map[string]time.Time{}, out: os.Stderr}
	g.rotate(false)
	return g
}

func randomString(alphabet string, n int) string {
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)] // bias is negligible for 31 symbols
	}
	return string(b)
}

func (g *SetupGate) rotate(announce bool) {
	c := randomString(codeAlphabet, 8)
	g.code = c[:4] + "-" + c[4:]
	g.attempts = 0
	if announce {
		g.announce()
	}
}

// announce prints a banner that is hard to miss in a wall of log lines. It is
// plain ASCII so it renders in any terminal, including the Windows console.
func (g *SetupGate) announce() {
	bar := strings.Repeat("=", 64)
	url := g.webURL
	if url == "" {
		url = "the web UI"
	}
	fmt.Fprintf(g.out, "\n\n\n  %s\n\n", bar)
	fmt.Fprintf(g.out, "   >>>  KRONDNS FIRST-RUN SETUP\n\n")
	fmt.Fprintf(g.out, "        1. Open   %s\n", url)
	fmt.Fprintf(g.out, "        2. Enter this code:\n\n")
	fmt.Fprintf(g.out, "        >>>>>>>>   SETUP CODE: %s   <<<<<<<<\n\n", g.code)
	fmt.Fprintf(g.out, "        The code works once and changes after 5 wrong attempts.\n")
	fmt.Fprintf(g.out, "\n  %s\n\n\n", bar)
}

// Announce prints the current code. Call it only when setup is actually pending.
// webURL is shown so the operator knows where to enter it.
func (g *SetupGate) Announce(webURL string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.webURL = webURL
	if g.code != "" {
		g.announce()
	}
}

// Code is what install.sh and the log show to the operator.
func (g *SetupGate) Code() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.code
}

// Verify checks a user-entered code. On success it returns a short-lived setup
// token. After too many wrong attempts the code is rotated, which makes online
// guessing pointless (and the new code is logged).
func (g *SetupGate) Verify(entered string) (token string, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.code == "" { // closed: setup is done, nothing can match
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(normalize(entered)), []byte(g.code)) == 1 {
		token = randomString("abcdefghijklmnopqrstuvwxyz0123456789", 40)
		g.tokens[token] = time.Now().Add(setupTokenTTL)
		return token, true
	}
	g.attempts++
	if g.attempts >= maxCodeAttempts {
		g.rotate(true)
	}
	return "", false
}

// Valid reports whether token is a live setup token.
func (g *SetupGate) Valid(token string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	exp, ok := g.tokens[token]
	if ok && time.Now().After(exp) {
		delete(g.tokens, token)
		return false
	}
	return ok
}

// Close invalidates everything once setup has completed.
func (g *SetupGate) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.code = ""
	g.tokens = map[string]time.Time{}
}

func normalize(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z':
			out = append(out, c-32)
		case c == ' ':
		default:
			out = append(out, c)
		}
	}
	// Accept the code typed without the dash.
	if len(out) == 8 {
		out = append(out[:4:4], append([]byte{'-'}, out[4:]...)...)
	}
	return string(out)
}
