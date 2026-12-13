package ratelimit

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

func ExtractClientIP(r *http.Request, trustedProxies []netip.Prefix) netip.Addr {
	if r == nil {
		return netip.Addr{}
	}

	remoteIP := parseAddrOrAddrPort(r.RemoteAddr)
	if !remoteIP.IsValid() || !isTrustedProxy(remoteIP, trustedProxies) {
		return remoteIP
	}

	xffValues := r.Header.Values("X-Forwarded-For")
	if len(xffValues) > 0 {
		var parts []string
		for _, header := range xffValues {
			for segment := range strings.SplitSeq(header, ",") {
				parts = append(parts, strings.TrimSpace(segment))
			}
		}
		for _, part := range slices.Backward(parts) {
			if part == "" {
				return remoteIP
			}
			addr, err := netip.ParseAddr(part)
			if err != nil {
				return remoteIP
			}
			addr = addr.Unmap()
			if !addr.IsValid() {
				return remoteIP
			}
			if !isTrustedProxy(addr, trustedProxies) {
				return addr
			}
		}
		return remoteIP
	}

	realIPValues := r.Header.Values("X-Real-IP")
	if len(realIPValues) == 1 {
		addr, err := netip.ParseAddr(strings.TrimSpace(realIPValues[0]))
		if err == nil {
			addr = addr.Unmap()
			if addr.IsValid() {
				return addr
			}
		}
	}
	return remoteIP
}

func NormalizeIP(addr netip.Addr) string {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return ""
	}
	if addr.Is4() {
		return netip.PrefixFrom(addr, 32).Masked().String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

func NormalizeSubnet(addr netip.Addr) string {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return ""
	}
	if addr.Is4() {
		return netip.PrefixFrom(addr, 24).Masked().String()
	}
	return netip.PrefixFrom(addr, 48).Masked().String()
}

func parseAddrOrAddrPort(raw string) netip.Addr {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return netip.Addr{}
	}
	if ap, err := netip.ParseAddrPort(trimmed); err == nil {
		return ap.Addr().Unmap()
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return addr.Unmap()
	}
	return netip.Addr{}
}

func isTrustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	addr = addr.Unmap()
	for _, p := range trusted {
		if p.Addr().Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
