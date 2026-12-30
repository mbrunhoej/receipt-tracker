package httpapi

import (
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP returns the address to count a client's requests by.
//
// Each proxy adds the address it was called from to the end of X-Forwarded-For. A client can send
// that header too, so only the last trustedProxies entries are true, and the first of those is the
// client. With 0, or if the header does not have that many, it is the address of the connection.
//
// An IPv6 address is cut down to its /64 network, because one client normally has all of it.
func ClientIP(r *http.Request, trustedProxies int) string {
	if trustedProxies > 0 {
		entries := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if len(entries) >= trustedProxies {
			entry := strings.TrimSpace(entries[len(entries)-trustedProxies])
			if address, ok := parseAddress(entry); ok {
				return clientNetwork(address)
			}
		}
	}
	if address, ok := parseAddress(r.RemoteAddr); ok {
		return clientNetwork(address)
	}
	return r.RemoteAddr
}

// parseAddress reads an address with or without a port.
func parseAddress(value string) (netip.Addr, bool) {
	if address, err := netip.ParseAddr(value); err == nil {
		return address, true
	}
	withPort, err := netip.ParseAddrPort(value)
	return withPort.Addr(), err == nil
}

func clientNetwork(address netip.Addr) string {
	address = address.Unmap().WithZone("")
	if address.Is4() {
		return address.String()
	}
	network, err := address.Prefix(64)
	if err != nil {
		return address.String()
	}
	return network.String()
}
