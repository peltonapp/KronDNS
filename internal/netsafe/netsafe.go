// Package netsafe makes outgoing HTTP requests to addresses people typed in (a push
// service, a dynamic DNS server) without letting them aim the server at its own network.
package netsafe

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// ErrPrivate is what a refused connection says.
var ErrPrivate = errors.New("that address is on a private network, which this instance does not allow")

// PublicAddr reports whether ip is an ordinary internet address: not loopback, private,
// link-local (which includes the cloud metadata address), multicast or unspecified.
func PublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified() && !ip.IsInterfaceLocalMulticast()
}

// Client returns an HTTP client that never follows redirects (the usual way to turn a
// harmless URL into a request to an internal one) and, unless allowPrivate, refuses to
// connect to anything but public addresses. The check runs on the address actually being
// dialled, after name resolution, so a name that points inside is caught too.
func Client(allowPrivate bool, timeout time.Duration) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip, err := netip.ParseAddr(host); err != nil || !PublicAddr(ip) {
				return ErrPrivate
			}
			return nil
		}
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{DialContext: d.DialContext, Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
