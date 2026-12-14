package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExtractClientIP(t *testing.T) {
	trusted := []netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("172.28.0.0/24"),
	}

	t.Run("ignores XFF and X-Real-IP from untrusted remote", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "198.51.100.42:54321"
		req.Header.Set("X-Forwarded-For", "203.0.113.10")
		req.Header.Set("X-Real-IP", "203.0.113.11")

		assert.Equal(t, netip.MustParseAddr("198.51.100.42"), ExtractClientIP(req, trusted))
	})

	t.Run("picks rightmost non-trusted across multiple XFF headers", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "172.28.0.2:44321"
		// Spoofed left header + real proxy chain in second header.
		req.Header.Add("X-Forwarded-For", "1.2.3.4")
		req.Header.Add("X-Forwarded-For", "203.0.113.77, 172.28.0.10, 127.0.0.1")

		assert.Equal(t, netip.MustParseAddr("203.0.113.77"), ExtractClientIP(req, trusted))
	})

	t.Run("fails closed on malformed right element without jumping left", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "127.0.0.1:8080"
		req.Header.Set("X-Forwarded-For", "203.0.113.77, not-an-ip, 172.28.0.1")

		assert.Equal(t, netip.MustParseAddr("127.0.0.1"), ExtractClientIP(req, trusted))
	})

	t.Run("fails closed on empty element in XFF", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "127.0.0.1:8080"
		req.Header.Set("X-Forwarded-For", "203.0.113.77, ")

		assert.Equal(t, netip.MustParseAddr("127.0.0.1"), ExtractClientIP(req, trusted))
	})

	t.Run("unmaps IPv4-mapped IPv6 remote and forwarded addresses", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "[::ffff:127.0.0.1]:8080"
		req.Header.Set("X-Forwarded-For", "::ffff:203.0.113.9, ::ffff:172.28.0.5")

		got := ExtractClientIP(req, trusted)
		assert.True(t, got.Is4())
		assert.Equal(t, netip.MustParseAddr("203.0.113.9"), got)
	})

	t.Run("uses X-Real-IP only when XFF absent and single valid header", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "[::1]:9000"
		req.Header.Set("X-Real-IP", "2001:db8:1:2::99")
		assert.Equal(t, netip.MustParseAddr("2001:db8:1:2::99"), ExtractClientIP(req, trusted))

		// Multiple X-Real-IP headers -> fail closed to remoteIP.
		req.Header.Add("X-Real-IP", "203.0.113.1")
		assert.Equal(t, netip.MustParseAddr("::1"), ExtractClientIP(req, trusted))
	})

	t.Run("returns remoteIP when all XFF entries are trusted", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "172.28.0.3:8080"
		req.Header.Set("X-Forwarded-For", "127.0.0.1, ::1")
		assert.Equal(t, netip.MustParseAddr("172.28.0.3"), ExtractClientIP(req, trusted))
	})

	t.Run("nil trusted proxies ignores all forwarding headers", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "127.0.0.1:8080"
		req.Header.Set("X-Forwarded-For", "203.0.113.5")
		assert.Equal(t, netip.MustParseAddr("127.0.0.1"), ExtractClientIP(req, nil))
	})
}

func TestNormalizeIPAndSubnet(t *testing.T) {
	v4 := netip.MustParseAddr("203.0.113.42")
	assert.Equal(t, "203.0.113.42/32", NormalizeIP(v4))
	assert.Equal(t, "203.0.113.0/24", NormalizeSubnet(v4))

	v4Mapped := netip.MustParseAddr("::ffff:203.0.113.42")
	assert.Equal(t, "203.0.113.42/32", NormalizeIP(v4Mapped))
	assert.Equal(t, "203.0.113.0/24", NormalizeSubnet(v4Mapped))

	v6 := netip.MustParseAddr("2001:db8:1:2:dead:beef:cafe:1")
	assert.Equal(t, "2001:db8:1:2::/64", NormalizeIP(v6))
	assert.Equal(t, "2001:db8:1::/48", NormalizeSubnet(v6))

	assert.Empty(t, NormalizeIP(netip.Addr{}))
	assert.Empty(t, NormalizeSubnet(netip.Addr{}))
}
