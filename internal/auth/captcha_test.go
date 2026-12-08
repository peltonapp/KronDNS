package auth

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func solve(c Challenge) string {
	for n := 0; n <= c.MaxNumber; n++ {
		if digest(c.Salt, n) == c.Challenge {
			b, _ := json.Marshal(Solution{Algorithm: c.Algorithm, Challenge: c.Challenge, Number: n, Salt: c.Salt, Signature: c.Signature})
			return base64.StdEncoding.EncodeToString(b)
		}
	}
	return ""
}

func TestCaptchaSolvedOnce(t *testing.T) {
	c := NewCaptcha()
	a := solve(c.New(2000))
	if a == "" || !c.Verify(a) {
		t.Fatal("a solved puzzle was refused")
	}
	if c.Verify(a) {
		t.Fatal("a solution was accepted twice")
	}
}

func TestCaptchaRefusals(t *testing.T) {
	c := NewCaptcha()
	good := solve(c.New(500))
	var s Solution
	raw, _ := base64.StdEncoding.DecodeString(good)
	json.Unmarshal(raw, &s)
	enc := func(s Solution) string { b, _ := json.Marshal(s); return base64.StdEncoding.EncodeToString(b) }

	wrong := s
	wrong.Number++
	forged := s
	forged.Signature = NewCaptcha().sign(s.Challenge) // signed by another key
	for name, payload := range map[string]string{
		"empty": "", "not base64": "%%%", "not json": base64.StdEncoding.EncodeToString([]byte("x")),
		"wrong number": enc(wrong), "other server's puzzle": enc(forged),
	} {
		if c.Verify(payload) {
			t.Errorf("%s accepted", name)
		}
	}
	if !c.Verify(good) {
		t.Fatal("refusals used up the good answer")
	}
}

func TestCaptchaExpires(t *testing.T) {
	c := NewCaptcha()
	now := time.Now()
	c.now = func() time.Time { return now }
	a := solve(c.New(500))
	c.now = func() time.Time { return now.Add(c.ttl + time.Second) }
	if c.Verify(a) {
		t.Fatal("an expired puzzle was accepted")
	}
}

func TestLimiterCountAndCap(t *testing.T) {
	l := NewLimiter(3, time.Minute)
	if n := l.Fail("a"); n != 1 {
		t.Fatalf("first failure = %d", n)
	}
	l.Fail("a")
	if l.Count("a") != 2 || l.Blocked("a") {
		t.Fatal("count or block is wrong")
	}
	if n := l.Fail("a"); n != 3 || !l.Blocked("a") {
		t.Fatalf("third = %d", n)
	}
	l.Reset("a")
	if l.Count("a") != 0 {
		t.Fatal("reset kept failures")
	}
	for i := 0; i < maxKeys+10; i++ {
		l.Fail(string(rune('a'+i%26)) + "-" + itoa(i))
	}
	if len(l.hits) > maxKeys {
		t.Fatalf("limiter grew past its cap: %d", len(l.hits))
	}
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}
