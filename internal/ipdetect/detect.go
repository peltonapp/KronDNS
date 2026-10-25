// Package ipdetect finds this server's public addresses by asking several
// independent sources and accepting an address only when enough of them agree.
package ipdetect

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Detector struct {
	HTTPS []string // echo endpoints returning the caller's address as plain text
	STUN  []string // host:port
	// Quorum is how many sources must agree. 0 means min(2, sources configured).
	Quorum int

	// Overridable in tests.
	client func(network string) *http.Client
	stun   func(network, server string, timeout time.Duration) (net.IP, error)
}

type Result struct {
	V4, V6 netip.Addr // zero value when no quorum was reached for that family
}

// publicOnly stops a malicious or misconfigured echo URL from being used to
// reach internal services: the check runs on the resolved IP at connect time,
// so DNS rebinding cannot get around it.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("blocked non-public address %s", ip)
	}
	return nil
}

// familyClient forces the connection over IPv4 ("tcp4") or IPv6 ("tcp6"), so the
// echo service reports the address of that family.
func familyClient(network string) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}
	return &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				return d.DialContext(ctx, network, addr)
			},
			DisableKeepAlives: true,
		},
		// An echo endpoint has no business redirecting us.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (d *Detector) httpClient(network string) *http.Client {
	if d.client != nil {
		return d.client(network)
	}
	return familyClient(network)
}

func (d *Detector) fetch(ctx context.Context, network, url string) (netip.Addr, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return netip.Addr{}, err
	}
	resp, err := d.httpClient(network).Do(req)
	if err != nil {
		return netip.Addr{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return netip.Addr{}, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	ip, err := netip.ParseAddr(strings.TrimSpace(string(body)))
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%s: not an address", url)
	}
	return ip.Unmap(), nil
}

func (d *Detector) stunQuery(network, server string) (netip.Addr, error) {
	f := d.stun
	if f == nil {
		f = STUN
	}
	ip, err := f(network, server, 4*time.Second)
	if err != nil {
		return netip.Addr{}, err
	}
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Addr{}, fmt.Errorf("stun %s: bad address", server)
	}
	return a.Unmap(), nil
}

// Detect queries every source once per family, in parallel.
func (d *Detector) Detect(ctx context.Context) Result {
	var v4, v6 []netip.Addr
	var mu sync.Mutex
	var wg sync.WaitGroup
	add := func(ip netip.Addr, err error) {
		if err != nil || !ip.IsValid() {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if ip.Is4() {
			v4 = append(v4, ip)
		} else {
			v6 = append(v6, ip)
		}
	}
	run := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }

	for _, u := range d.HTTPS {
		u := u
		// A "tcp4" connection can only yield an IPv4 answer and vice versa, so a
		// source that returns the wrong family is simply dropped by the family check.
		run(func() {
			ip, err := d.fetch(ctx, "tcp4", u)
			if err == nil && ip.Is4() {
				add(ip, nil)
			}
		})
		run(func() {
			ip, err := d.fetch(ctx, "tcp6", u)
			if err == nil && ip.Is6() {
				add(ip, nil)
			}
		})
	}
	for _, s := range d.STUN {
		s := s
		run(func() {
			ip, err := d.stunQuery("udp4", s)
			if err == nil && ip.Is4() {
				add(ip, nil)
			}
		})
		run(func() {
			ip, err := d.stunQuery("udp6", s)
			if err == nil && ip.Is6() {
				add(ip, nil)
			}
		})
	}
	wg.Wait()

	q := d.Quorum
	if q <= 0 {
		q = min(2, len(d.HTTPS)+len(d.STUN))
	}
	return Result{V4: quorum(v4, q), V6: quorum(v6, q)}
}

// quorum returns the address reported by at least q sources, if exactly one
// address reaches that bar. Two addresses both reaching it means the sources
// disagree, which is treated as no answer rather than picking one.
func quorum(ips []netip.Addr, q int) netip.Addr {
	counts := map[netip.Addr]int{}
	for _, ip := range ips {
		counts[ip]++
	}
	var winner netip.Addr
	n := 0
	for ip, c := range counts {
		if c >= q {
			winner = ip
			n++
		}
	}
	if n == 1 {
		return winner
	}
	return netip.Addr{}
}
