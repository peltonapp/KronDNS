// Package drift compares what the authoritative nameserver serves with what
// KronDNS believes it applied.
package drift

import (
	"fmt"
	"net"
	"time"

	"github.com/miekg/dns"
)

// Query asks nameserver (host:port) for name's A or AAAA records directly and
// returns the addresses. It fails if the answer is not authoritative.
func Query(nameserver, name string, qtype uint16) ([]net.IP, error) {
	if qtype != dns.TypeA && qtype != dns.TypeAAAA {
		return nil, fmt.Errorf("drift: unsupported type %d", qtype)
	}
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	m.RecursionDesired = false
	c := &dns.Client{Timeout: 5 * time.Second}
	r, _, err := c.Exchange(m, nameserver)
	if err != nil {
		return nil, err
	}
	if r.Truncated {
		c.Net = "tcp"
		if r, _, err = c.Exchange(m, nameserver); err != nil {
			return nil, err
		}
	}
	if r.Rcode != dns.RcodeSuccess {
		return nil, fmt.Errorf("drift: rcode %s", dns.RcodeToString[r.Rcode])
	}
	if !r.Authoritative {
		return nil, fmt.Errorf("drift: %s is not authoritative for %s", nameserver, name)
	}
	var ips []net.IP
	for _, rr := range r.Answer {
		switch v := rr.(type) {
		case *dns.A:
			ips = append(ips, v.A)
		case *dns.AAAA:
			ips = append(ips, v.AAAA)
		}
	}
	return ips, nil
}
