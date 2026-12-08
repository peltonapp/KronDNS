package cli

import (
	"strings"
)

// args is a small argument reader that accepts flags before, between and after the
// positional words ("hosts add example.com --credential main"), which the standard
// flag package does not.
type args struct {
	pos   []string
	flags map[string][]string
	bools map[string]bool
}

// boolFlags are the flags that take no value.
var boolFlags = map[string]bool{"json": true, "yes": true, "y": true, "help": true, "password-stdin": true, "all": true}

func newArgs(argv []string) *args {
	a := &args{flags: map[string][]string{}, bools: map[string]bool{}}
	for i := 0; i < len(argv); i++ {
		w := argv[i]
		if w == "--" {
			a.pos = append(a.pos, argv[i+1:]...)
			break
		}
		if !strings.HasPrefix(w, "-") || w == "-" {
			a.pos = append(a.pos, w)
			continue
		}
		name := strings.TrimLeft(w, "-")
		val, hasVal := "", false
		if k, v, ok := strings.Cut(name, "="); ok {
			name, val, hasVal = k, v, true
		}
		if boolFlags[name] && !hasVal {
			a.bools[name] = true
			continue
		}
		if !hasVal && i+1 < len(argv) {
			i++
			val, hasVal = argv[i], true
		}
		if !hasVal {
			a.flags[name] = append(a.flags[name], "")
			continue
		}
		a.flags[name] = append(a.flags[name], val)
	}
	return a
}

func (a *args) flag(name string) string {
	if v := a.flags[name]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}
func (a *args) all(name string) []string { return a.flags[name] }
func (a *args) has(name string) bool     { return a.bools[name] || len(a.flags[name]) > 0 }
func (a *args) json() bool               { return a.bools["json"] }
func (a *args) yes() bool                { return a.bools["yes"] || a.bools["y"] }

// need returns exactly n positional words or a usage error.
func (a *args) need(n int, what string) ([]string, error) {
	if len(a.pos) != n {
		return nil, usage("expected %s", what)
	}
	return a.pos, nil
}
