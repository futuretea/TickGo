package api

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

var defaultTrustedProxies = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("fc00::/7"),
}

// ParseTrustedProxiesCSV splits a comma-separated IP/CIDR list and validates every entry.
// An empty or whitespace-only string returns nil (use default loopback/private set when TrustProxy=true).
func ParseTrustedProxiesCSV(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			return nil, errors.New("invalid trusted proxies list: empty entry")
		}
		out = append(out, trimmed)
	}
	if _, err := ParseTrustedProxies(out); err != nil {
		return nil, err
	}
	return out, nil
}

// ParseTrustedProxies validates and normalizes IP addresses or CIDR ranges into netip.Prefix entries.
func ParseTrustedProxies(raw []string) ([]netip.Prefix, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	prefixes := make([]netip.Prefix, 0, len(raw))
	for _, entry := range raw {
		p, err := parseTrustedProxyEntry(entry)
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, p)
	}
	return prefixes, nil
}

func parseTrustedProxyEntry(entry string) (netip.Prefix, error) {
	trimmed := strings.TrimSpace(entry)
	if trimmed == "" {
		return netip.Prefix{}, errors.New("trusted proxy entry cannot be empty")
	}
	if strings.Contains(trimmed, "%") {
		return netip.Prefix{}, fmt.Errorf("invalid trusted proxy %q: IPv6 zone is not allowed", trimmed)
	}
	if strings.Contains(trimmed, "/") {
		p, err := netip.ParsePrefix(trimmed)
		if err != nil {
			return netip.Prefix{}, fmt.Errorf("invalid trusted proxy CIDR %q: %w", trimmed, err)
		}
		if p.Addr().Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		return p.Masked(), nil
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("invalid trusted proxy IP %q: %w", trimmed, err)
	}
	if addr.Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("invalid trusted proxy %q: IPv6 zone is not allowed", trimmed)
	}
	unmapped := addr.Unmap()
	return netip.PrefixFrom(unmapped, unmapped.BitLen()), nil
}

type trustedProxyMatcher struct {
	trustProxy bool
	prefixes   []netip.Prefix
}

func newTrustedProxyMatcher(trustProxy bool, raw []string) (trustedProxyMatcher, error) {
	prefixes, err := ParseTrustedProxies(raw)
	if err != nil {
		return trustedProxyMatcher{}, err
	}
	if trustProxy && len(prefixes) == 0 {
		prefixes = defaultTrustedProxies
	}
	return trustedProxyMatcher{
		trustProxy: trustProxy,
		prefixes:   prefixes,
	}, nil
}

func (m trustedProxyMatcher) isTrusted(addr netip.Addr) bool {
	for _, p := range m.prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (m trustedProxyMatcher) clientIP(r *http.Request) string {
	peerHost := extractRemoteHost(r.RemoteAddr)
	rawPeer, err := netip.ParseAddr(peerHost)
	if err != nil {
		return peerHost
	}
	peerAddr := rawPeer.WithZone("").Unmap()
	peerStr := peerAddr.String()
	if !m.trustProxy || !m.isTrusted(peerAddr) {
		return peerStr
	}
	return m.resolveForwardedIP(r, peerStr)
}

func (m trustedProxyMatcher) resolveForwardedIP(r *http.Request, peerStr string) string {
	// Scan all X-Forwarded-For header lines right-to-left (RFC 9110 §5.3), skipping trusted proxy hops.
	var (
		sawXFF             bool
		leftmostTrusted    netip.Addr
		hasLeftmostTrusted bool
	)
	xffHeaders := r.Header.Values("X-Forwarded-For")
	for i := len(xffHeaders) - 1; i >= 0; i-- {
		parts := strings.Split(xffHeaders[i], ",")
		for j := len(parts) - 1; j >= 0; j-- {
			token := strings.TrimSpace(parts[j])
			if token == "" {
				continue
			}
			sawXFF = true
			addr, ok := parseForwardedAddr(token)
			if !ok {
				return peerStr
			}
			if !m.isTrusted(addr) {
				return addr.String()
			}
			leftmostTrusted = addr
			hasLeftmostTrusted = true
		}
	}
	if sawXFF {
		if hasLeftmostTrusted {
			return leftmostTrusted.String()
		}
		return peerStr
	}
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		if addr, ok := parseForwardedAddr(realIP); ok {
			return addr.String()
		}
	}
	return peerStr
}

func extractRemoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(remoteAddr)
}

func parseForwardedAddr(raw string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(raw)
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}
