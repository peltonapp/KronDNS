package provider

import (
	"fmt"
	"regexp"
	"strings"
)

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// splitDomains reads a list typed into a credential: "example.com, Example.org." becomes
// [example.com example.org]. Commas, semicolons and white space all separate; case and a
// trailing dot are ignored; repeats are dropped. A name that is not a domain is an error.
func splitDomains(s string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, d := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' }) {
		d = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(d), "."))
		if d == "" {
			continue
		}
		if !domainRe.MatchString(d) {
			return nil, fmt.Errorf("%q is not a domain name", d)
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out, nil
}

// pickDomain is the longest listed domain that fqdn is, or lies inside.
func pickDomain(list []string, fqdn string) (string, bool) {
	fqdn = strings.ToLower(strings.TrimSuffix(fqdn, "."))
	best := ""
	for _, d := range list {
		if (fqdn == d || strings.HasSuffix(fqdn, "."+d)) && len(d) > len(best) {
			best = d
		}
	}
	return best, best != ""
}
