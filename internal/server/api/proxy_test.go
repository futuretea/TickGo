package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrustedProxyParseValidation(t *testing.T) {
	// Empty CSV / empty slice means unset (use defaults when TrustProxy=true).
	if parts, err := ParseTrustedProxiesCSV(""); err != nil || len(parts) != 0 {
		t.Fatalf("ParseTrustedProxiesCSV(\"\") = (%v, %v), want (nil, nil)", parts, err)
	}
	if parts, err := ParseTrustedProxiesCSV("   "); err != nil || len(parts) != 0 {
		t.Fatalf("ParseTrustedProxiesCSV(spaces) = (%v, %v), want (nil, nil)", parts, err)
	}

	validCSV := "127.0.0.1, ::1, 173.245.48.0/20, fc00::/7"
	parts, err := ParseTrustedProxiesCSV(validCSV)
	if err != nil {
		t.Fatalf("ParseTrustedProxiesCSV(valid) failed: %v", err)
	}
	if len(parts) != 4 {
		t.Fatalf("expected 4 parsed entries, got %v", parts)
	}
	prefixes, err := ParseTrustedProxies(parts)
	if err != nil || len(prefixes) != 4 {
		t.Fatalf("ParseTrustedProxies(valid) = (%v, %v), want 4 prefixes", prefixes, err)
	}

	invalidCSVs := []string{
		",",
		"127.0.0.1,",
		",127.0.0.1",
		"127.0.0.1,,10.0.0.1",
		"not-a-cidr",
		"10.0.0.1/99",
		"2001:db8::1%eth0",
		"fe80::1%en0/64",
	}
	for _, bad := range invalidCSVs {
		if _, err := ParseTrustedProxiesCSV(bad); err == nil {
			t.Errorf("ParseTrustedProxiesCSV(%q) unexpectedly succeeded", bad)
		}
	}

	invalidSlices := [][]string{
		{""},
		{"   "},
		{"127.0.0.1", "bad-ip"},
		{"2001:db8::1%lo0"},
		{"192.168.1.0/33"},
	}
	for _, bad := range invalidSlices {
		if _, err := ParseTrustedProxies(bad); err == nil {
			t.Errorf("ParseTrustedProxies(%v) unexpectedly succeeded", bad)
		}
		if _, err := newTrustedProxyMatcher(false, bad); err == nil {
			t.Errorf("newTrustedProxyMatcher(trustProxy=false, %v) must still fail fast on invalid proxy config", bad)
		}
	}
}

func TestTrustedProxyClientIPParsingAndSpoofRejection(t *testing.T) {
	defaultMatcher, err := newTrustedProxyMatcher(true, nil)
	if err != nil {
		t.Fatalf("newTrustedProxyMatcher(default): %v", err)
	}
	disabledMatcher, err := newTrustedProxyMatcher(false, nil)
	if err != nil {
		t.Fatalf("newTrustedProxyMatcher(disabled): %v", err)
	}
	multiHopMatcher, err := newTrustedProxyMatcher(true, []string{"127.0.0.1/32", "173.245.48.0/20"})
	if err != nil {
		t.Fatalf("newTrustedProxyMatcher(multiHop): %v", err)
	}

	cases := []struct {
		name       string
		matcher    trustedProxyMatcher
		remoteAddr string
		xff        []string
		xRealIP    string
		want       string
	}{
		{
			name:       "TrustProxyFalseIgnoresHeadersFromLoopback",
			matcher:    disabledMatcher,
			remoteAddr: "127.0.0.1:45678",
			xff:        []string{"203.0.113.9"},
			xRealIP:    "203.0.113.10",
			want:       "127.0.0.1",
		},
		{
			name:       "UntrustedPublicPeerSpoofedXFFAndXRealIPIgnored",
			matcher:    defaultMatcher,
			remoteAddr: "198.51.100.99:5555",
			xff:        []string{"203.0.113.10"},
			xRealIP:    "203.0.113.11",
			want:       "198.51.100.99",
		},
		{
			name:       "LoopbackProxyExtractsRightmostUntrustedXFF",
			matcher:    defaultMatcher,
			remoteAddr: "127.0.0.1:45678",
			xff:        []string{"198.51.100.1, 203.0.113.9"},
			want:       "203.0.113.9",
		},
		{
			name:       "IPv4MappedIPv6DockerBridgePeerMatchesDefaultPrivate",
			matcher:    defaultMatcher,
			remoteAddr: "[::ffff:172.18.0.2]:45678",
			xff:        []string{"198.51.100.1, 203.0.113.9"},
			want:       "203.0.113.9",
		},
		{
			name:       "IPv6ZonedLoopbackPeerStripsZoneAndMatchesLoopback",
			matcher:    defaultMatcher,
			remoteAddr: "[::1%lo0]:45678",
			xff:        []string{"203.0.113.15"},
			want:       "203.0.113.15",
		},
		{
			name:       "MultiHeaderXFFUsesRightmostLineFirst",
			matcher:    defaultMatcher,
			remoteAddr: "127.0.0.1:45678",
			xff:        []string{"10.0.0.1", "198.51.100.42"},
			want:       "198.51.100.42",
		},
		{
			name:       "MultiHopExplicitTrustedCIDRSkipsCDNAndStopsAtClient",
			matcher:    multiHopMatcher,
			remoteAddr: "127.0.0.1:45678",
			xff:        []string{"198.51.100.1, 203.0.113.9, 173.245.48.10"},
			want:       "203.0.113.9",
		},
		{
			name:       "ExplicitTrustedCIDRDoesNotTrustUnlistedPrivatePeer",
			matcher:    multiHopMatcher,
			remoteAddr: "172.18.0.2:45678",
			xff:        []string{"203.0.113.9"},
			want:       "172.18.0.2",
		},
		{
			name:       "AllTrustedXFFChainReturnsLeftmostValidTrustedIP",
			matcher:    defaultMatcher,
			remoteAddr: "127.0.0.1:45678",
			xff:        []string{"192.168.1.50, 172.18.0.3"},
			want:       "192.168.1.50",
		},
		{
			name:       "MalformedRightmostXFFFallsBackToPeerWithoutUsingXRealIP",
			matcher:    defaultMatcher,
			remoteAddr: "127.0.0.1:45678",
			xff:        []string{"203.0.113.9, not-an-ip"},
			xRealIP:    "203.0.113.88",
			want:       "127.0.0.1",
		},
		{
			name:       "ZonedIPv6InXFFRejectedAndFallsBackToPeer",
			matcher:    defaultMatcher,
			remoteAddr: "127.0.0.1:45678",
			xff:        []string{"2001:db8::1%eth0"},
			xRealIP:    "203.0.113.88",
			want:       "127.0.0.1",
		},
		{
			name:       "EmptyXFFFallsBackToValidXRealIP",
			matcher:    defaultMatcher,
			remoteAddr: "127.0.0.1:45678",
			xff:        []string{"   "},
			xRealIP:    "203.0.113.77",
			want:       "203.0.113.77",
		},
		{
			name:       "MalformedOrZonedXRealIPFallsBackToPeer",
			matcher:    defaultMatcher,
			remoteAddr: "127.0.0.1:45678",
			xRealIP:    "2001:db8::2%en0",
			want:       "127.0.0.1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
			req.RemoteAddr = tc.remoteAddr
			for _, h := range tc.xff {
				req.Header.Add("X-Forwarded-For", h)
			}
			if tc.xRealIP != "" {
				req.Header.Set("X-Real-IP", tc.xRealIP)
			}
			if got := tc.matcher.clientIP(req); got != tc.want {
				t.Fatalf("clientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}
