// Package version parses and compares KronDNS versions. Releases follow Semantic
// Versioning 2.0.0 (https://semver.org) and are tagged "vMAJOR.MINOR.PATCH"; the
// binary itself carries the version without the "v". Builds that are not releases
// report Dev ("0.0.0-indev") and are never offered an update.
package version

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Dev is the version of every build that is not a tagged release.
const Dev = "0.0.0-indev"

// V is a parsed semantic version.
type V struct {
	Major, Minor, Patch uint64
	Pre                 []string // dot-separated pre-release identifiers
}

// Parse accepts "1.2.3", "v1.2.3", "1.2.3-rc.1" and "1.2.3+build" (the build
// metadata is dropped, as it takes no part in precedence).
func Parse(s string) (V, error) {
	orig := s
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var pre string
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s, pre = s[:i], s[i+1:]
		if pre == "" {
			return V{}, fmt.Errorf("version %q: empty pre-release", orig)
		}
	}
	nums := strings.Split(s, ".")
	if len(nums) != 3 {
		return V{}, fmt.Errorf("version %q: want MAJOR.MINOR.PATCH", orig)
	}
	var v V
	for i, dst := range []*uint64{&v.Major, &v.Minor, &v.Patch} {
		if len(nums[i]) > 1 && nums[i][0] == '0' {
			return V{}, fmt.Errorf("version %q: leading zero in %q", orig, nums[i])
		}
		n, err := strconv.ParseUint(nums[i], 10, 64)
		if err != nil {
			return V{}, fmt.Errorf("version %q: bad number %q", orig, nums[i])
		}
		*dst = n
	}
	if pre != "" {
		v.Pre = strings.Split(pre, ".")
		for _, id := range v.Pre {
			if id == "" || strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-") != "" {
				return V{}, fmt.Errorf("version %q: bad pre-release identifier %q", orig, id)
			}
		}
	}
	return v, nil
}

func (v V) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if len(v.Pre) > 0 {
		s += "-" + strings.Join(v.Pre, ".")
	}
	return s
}

// Compare returns -1, 0 or 1 following semver precedence.
func Compare(a, b V) int {
	for _, p := range [][2]uint64{{a.Major, b.Major}, {a.Minor, b.Minor}, {a.Patch, b.Patch}} {
		if p[0] != p[1] {
			if p[0] < p[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(a.Pre) == 0 && len(b.Pre) == 0:
		return 0
	case len(a.Pre) == 0:
		return 1 // a release outranks its pre-releases
	case len(b.Pre) == 0:
		return -1
	}
	for i := 0; i < len(a.Pre) && i < len(b.Pre); i++ {
		if c := cmpID(a.Pre[i], b.Pre[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(a.Pre) < len(b.Pre):
		return -1
	case len(a.Pre) > len(b.Pre):
		return 1
	}
	return 0
}

func cmpID(a, b string) int {
	an, aerr := strconv.ParseUint(a, 10, 64)
	bn, berr := strconv.ParseUint(b, 10, 64)
	switch {
	case aerr == nil && berr == nil:
		if an < bn {
			return -1
		} else if an > bn {
			return 1
		}
		return 0
	case aerr == nil:
		return -1 // numeric identifiers sort before alphanumeric ones
	case berr == nil:
		return 1
	}
	return strings.Compare(a, b)
}

// IsRelease reports whether s is a stable release (no pre-release part) rather than
// a development or pre-release build.
func IsRelease(s string) bool {
	v, err := Parse(s)
	return err == nil && len(v.Pre) == 0
}

// describe matches what `git describe` appends to a build made after a tag
// ("1.0.0-3-gabc1234", "-dirty"): a development build, not the release.
var describe = regexp.MustCompile(`-\d+-g[0-9a-f]{4,}(-dirty)?$|-dirty$`)

// IsDev reports whether s is a development build rather than a release or a
// pre-release: the default Dev version, something unparseable, or a git-describe string.
func IsDev(s string) bool {
	if s == Dev || describe.MatchString(s) {
		return true
	}
	_, err := Parse(s)
	return err != nil
}

// Newer reports whether candidate is a higher version than current. Unparseable
// input is never newer, and a development build is never told to update.
func Newer(current, candidate string) bool {
	if IsDev(current) {
		return false
	}
	c, err := Parse(current)
	if err != nil {
		return false
	}
	n, err := Parse(candidate)
	return err == nil && Compare(c, n) < 0
}
