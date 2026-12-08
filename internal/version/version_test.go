package version

import "testing"

func TestParse(t *testing.T) {
	good := map[string]string{
		"1.2.3": "1.2.3", "v1.2.3": "1.2.3", "0.0.0-indev": "0.0.0-indev",
		"1.0.0-rc.1+build.5": "1.0.0-rc.1", " v2.10.0 ": "2.10.0",
	}
	for in, want := range good {
		v, err := Parse(in)
		if err != nil || v.String() != want {
			t.Errorf("Parse(%q) = %v, %v; want %s", in, v, err, want)
		}
	}
	for _, in := range []string{"", "1", "1.2", "1.2.3.4", "01.2.3", "a.b.c", "1.2.3-", "1.2.3-a..b", "1.2.3-a_b", "-1.2.3"} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) succeeded, want error", in)
		}
	}
}

// The precedence example from semver.org section 11.
func TestComparePrecedence(t *testing.T) {
	order := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "1.1.0", "2.0.0", "10.0.0"}
	for i := range order {
		for j := range order {
			a, _ := Parse(order[i])
			b, _ := Parse(order[j])
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := Compare(a, b); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", order[i], order[j], got, want)
			}
		}
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		cur, cand string
		want      bool
	}{
		{"1.0.0", "v1.0.1", true},
		{"1.0.0", "v1.0.0", false},
		{"1.2.0", "v1.1.9", false},
		{"1.0.0-rc.1", "v1.0.0", true},
		{"0.9.0", "v1.0.0", true},
		{"1.0.0", "garbage", false},
		{"garbage", "v1.0.0", false},
		{Dev, "v1.0.0", false}, // a dev build is never told to update
	}
	for _, c := range cases {
		if got := Newer(c.cur, c.cand); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.cur, c.cand, got, c.want)
		}
	}
}

func TestIsRelease(t *testing.T) {
	if !IsRelease("v1.0.0") || IsRelease(Dev) || IsRelease("1.0.0-rc.1") || IsRelease("nope") {
		t.Error("IsRelease gave a wrong answer")
	}
}

func TestIsDev(t *testing.T) {
	for s, want := range map[string]bool{
		Dev: true, "": true, "garbage": true, "1.0.0-3-gabc1234": true, "1.0.0-3-gabc1234-dirty": true, "1.0.0-dirty": true,
		"1.0.0": false, "v1.0.0": false, "1.2.0-rc.1": false,
	} {
		if got := IsDev(s); got != want {
			t.Errorf("IsDev(%q) = %v, want %v", s, got, want)
		}
	}
	if Newer("1.0.0-3-gabc1234", "v1.0.0") {
		t.Error("a build after a tag was told to update to that tag")
	}
}
