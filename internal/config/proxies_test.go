package config

import "testing"

func TestParseProxies(t *testing.T) {
	got, err := ParseProxies(" 10.0.0.0/8, 172.18.0.2 ,,::1")
	if err != nil || len(got) != 3 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got[1].String() != "172.18.0.2/32" || got[2].String() != "::1/128" {
		t.Fatalf("single addresses should become host prefixes: %v", got)
	}
	if _, err := ParseProxies("10.0.0.0/8, nope"); err == nil {
		t.Fatal("expected an error for a bad entry")
	}
	if got, err := ParseProxies(""); err != nil || len(got) != 0 {
		t.Fatalf("empty list: %v, %v", got, err)
	}
}
