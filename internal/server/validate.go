package server

import (
	"errors"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{2,31}$`)

type validationError struct{ field, msg string }

func (e validationError) Error() string { return e.msg }

func bad(field, msg string) error { return validationError{field, msg} }

func validUsername(s string) error {
	if !usernameRe.MatchString(s) {
		return bad("username", "3-32 characters: letters, digits, dot, dash, underscore")
	}
	return nil
}

func validEmail(s string) error {
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 {
		return bad("email", "enter a valid email address")
	}
	return nil
}

func validDisplayName(s string) error {
	if n := utf8.RuneCountInString(s); n < 1 || n > 64 {
		return bad("displayName", "1-64 characters")
	}
	return nil
}

// Length only, no composition rules (NIST 800-63B).
func validPassword(s string) error {
	if n := utf8.RuneCountInString(s); n < 10 {
		return bad("password", "use at least 10 characters")
	} else if n > 256 {
		return bad("password", "at most 256 characters")
	}
	return nil
}

func validPublicURL(s string) (string, error) {
	u, err := url.Parse(strings.TrimRight(s, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", bad("publicUrl", "enter a full http(s) URL, e.g. https://dns.example.com")
	}
	return u.String(), nil
}

func validHostPort(field, s string) error {
	h, p, err := net.SplitHostPort(s)
	if err != nil || h == "" {
		return bad(field, "expected host:port")
	}
	if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
		return bad(field, "invalid port")
	}
	return nil
}

func validHTTPSURL(field, s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return bad(field, "must be an https:// URL")
	}
	return nil
}

func asValidation(err error) (validationError, bool) {
	var v validationError
	ok := errors.As(err, &v)
	return v, ok
}
