package auth

import (
	"strings"
	"testing"
	"time"
)

func TestSetupGateRotatesAfterFailures(t *testing.T) {
	g := NewSetupGate()
	first := g.Code()
	for i := 0; i < maxCodeAttempts; i++ {
		if _, ok := g.Verify("WRONG-CODE"); ok {
			t.Fatal("wrong code accepted")
		}
	}
	if g.Code() == first {
		t.Fatal("code was not rotated after repeated failures")
	}
	if _, ok := g.Verify(first); ok {
		t.Fatal("rotated-out code still works")
	}
}

func TestSetupGateAcceptsLooseInput(t *testing.T) {
	g := NewSetupGate()
	c := g.Code()
	typed := " " + string([]byte{c[0] + 32*b2i(c[0] >= 'A' && c[0] <= 'Z')}) + c[1:4] + c[5:] + " " // lowercase first char, no dash
	tok, ok := g.Verify(typed)
	if !ok || !g.Valid(tok) {
		t.Fatalf("loose input rejected: %q", typed)
	}
	g.Close()
	if g.Valid(tok) {
		t.Fatal("token valid after Close")
	}
}

func b2i(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		l.Fail("k")
	}
	if !l.Blocked("k") {
		t.Fatal("not blocked")
	}
	l.Reset("k")
	if l.Blocked("k") {
		t.Fatal("still blocked after reset")
	}
}

func TestClosedGateRejectsEverything(t *testing.T) {
	g := NewSetupGate()
	g.Close()
	if _, ok := g.Verify(""); ok {
		t.Fatal("empty code accepted after Close")
	}
	if _, ok := g.Verify("AAAA-AAAA"); ok {
		t.Fatal("code accepted after Close")
	}
}

func TestAnnounceBannerIsProminent(t *testing.T) {
	var buf strings.Builder
	g := NewSetupGate()
	g.out = &buf
	g.Announce("http://localhost:8080")
	out := buf.String()
	for _, want := range []string{"SETUP CODE: " + g.Code(), ">>>", "http://localhost:8080", "====="} {
		if !strings.Contains(out, want) {
			t.Errorf("banner missing %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "\n") < 10 {
		t.Error("banner should have breathing room around it")
	}
	g.Close()
	buf.Reset()
	g.Announce("x")
	if buf.Len() != 0 {
		t.Error("a closed gate must not print a code")
	}
}
