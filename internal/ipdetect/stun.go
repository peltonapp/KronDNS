package ipdetect

import (
	"fmt"
	"net"
	"time"

	"github.com/pion/stun/v3"
)

// STUN asks a STUN server for the public address seen for network
// ("udp4" or "udp6"). Server is host:port.
func STUN(network, server string, timeout time.Duration) (net.IP, error) {
	c, err := stun.Dial(network, server)
	if err != nil {
		return nil, err
	}
	defer c.Close()

	msg, err := stun.Build(stun.TransactionID, stun.BindingRequest)
	if err != nil {
		return nil, err
	}
	var (
		ip   net.IP
		derr error
	)
	c.SetRTO(timeout)
	if err := c.Do(msg, func(res stun.Event) {
		if res.Error != nil {
			derr = res.Error
			return
		}
		var addr stun.XORMappedAddress
		if err := addr.GetFrom(res.Message); err != nil {
			derr = err
			return
		}
		ip = addr.IP
	}); err != nil {
		return nil, err
	}
	if derr != nil {
		return nil, derr
	}
	if ip == nil {
		return nil, fmt.Errorf("stun: no mapped address from %s", server)
	}
	return ip, nil
}
