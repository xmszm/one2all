// Package anet is one2all's minimal adapter for Pion stdnet. Upstream v0.0.5
// links the private net.zoneCache symbol, which Go 1.27 disallows on Android.
// Only the phone module replaces this dependency. No private runtime APIs.
package anet

import (
	"net"
	"runtime"
	"time"
)

// An Android app often cannot enumerate interfaces. Ask the kernel for the
// default route's source address, without sending any packets. Do not bypass
// VPN policy or claim that this is a complete list of physical interfaces.
var routes = [...]string{"192.0.2.1:9", "[2001:db8::1]:9"}

func Interfaces() ([]net.Interface, error) {
	if runtime.GOOS != "android" {
		return net.Interfaces()
	}
	return []net.Interface{{Index: 1, Name: "default", Flags: net.FlagUp, MTU: 1280}}, nil
}
func InterfaceAddrsByInterface(i *net.Interface) ([]net.Addr, error) {
	if runtime.GOOS != "android" {
		return i.Addrs()
	}
	var addrs []net.Addr
	for _, dst := range routes {
		c, err := net.DialTimeout("udp", dst, 300*time.Millisecond)
		if err != nil {
			continue
		}
		ip := c.LocalAddr().(*net.UDPAddr).IP
		c.Close()
		if !ip.IsGlobalUnicast() {
			continue
		}
		bits := 128
		if ip.To4() != nil {
			bits = 32
		}
		addrs = append(addrs, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return addrs, nil
}
