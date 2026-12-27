package config

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// ParseProxyPrefix parses a CIDR or a single IP address.
func ParseProxyPrefix(value string) (netip.Prefix, error) {
	value = strings.TrimSpace(value)

	if strings.Contains(value, "/") {
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return netip.Prefix{}, err
		}
		if prefix.Addr().Is4In6() {
			return netip.Prefix{}, fmt.Errorf("IPv4-mapped IPv6 CIDR is not supported")
		}
		if prefix.Addr().Zone() != "" {
			return netip.Prefix{}, fmt.Errorf("IPv6 zone is not supported")
		}

		return prefix.Masked(), nil
	}

	address, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Prefix{}, err
	}
	if address.Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("IPv6 zone is not supported")
	}

	address = address.Unmap()
	return netip.PrefixFrom(address, address.BitLen()), nil
}

// TrustedProxyPrefixes returns validated and normalized proxy ranges.
func (http HTTPConfig) TrustedProxyPrefixes() []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(http.TrustedProxies))

	for _, entry := range http.TrustedProxies {
		if prefix, err := ParseProxyPrefix(entry); err == nil {
			prefixes = append(prefixes, prefix)
		}
	}

	return prefixes
}

func ClientAddress(remoteAddr string, forwarded []string, trusted []netip.Prefix) string {
	_, peer, ok := splitPeer(remoteAddr)
	if !ok {
		return "unknown"
	}
	if !containsAddress(trusted, peer) {
		return peer.String()
	}

	for headerIndex := len(forwarded) - 1; headerIndex >= 0; headerIndex-- {
		hops := strings.Split(forwarded[headerIndex], ",")

		for index := len(hops) - 1; index >= 0; index-- {
			hop, err := netip.ParseAddr(strings.TrimSpace(hops[index]))
			if err != nil || hop.Zone() != "" {
				return peer.String()
			}

			hop = hop.Unmap()
			if !containsAddress(trusted, hop) {
				return hop.String()
			}
		}
	}

	return peer.String()
}

// FromTrustedProxy reports whether the TCP peer is trusted.
func FromTrustedProxy(remoteAddr string, trusted []netip.Prefix) bool {
	_, peer, ok := splitPeer(remoteAddr)
	return ok && containsAddress(trusted, peer)
}

// splitPeer parses a host:port or bare IP address.
func splitPeer(remoteAddr string) (string, netip.Addr, bool) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}

	address, err := netip.ParseAddr(host)
	if err != nil || address.Zone() != "" {
		return host, netip.Addr{}, false
	}

	return host, address.Unmap(), true
}

func containsAddress(prefixes []netip.Prefix, address netip.Addr) bool {
	if !address.IsValid() {
		return false
	}

	address = address.Unmap()
	for _, prefix := range prefixes {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}
