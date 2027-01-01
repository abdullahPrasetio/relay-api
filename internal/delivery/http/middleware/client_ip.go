package middleware

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// ParseTrustedProxies parses a comma-separated list of IPs and CIDR ranges.
func ParseTrustedProxies(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil {
			addr = addr.Unmap()
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy %q is not an IP or CIDR", entry)
		}
		out = append(out, prefix.Masked())
	}
	return out, nil
}

// WithTrustedProxies makes c.IP() honour X-Forwarded-For only when the request
// comes from one of proxies. Combine it with the ClientIP middleware.
func WithTrustedProxies(cfg fiber.Config, proxies []netip.Prefix) fiber.Config {
	cfg.EnableTrustedProxyCheck = true
	cfg.EnableIPValidation = true
	cfg.ProxyHeader = fiber.HeaderXForwardedFor
	cfg.TrustedProxies = nil
	for _, p := range proxies {
		cfg.TrustedProxies = append(cfg.TrustedProxies, p.String())
	}
	return cfg
}

// ClientIP reduces X-Forwarded-For to the real client address. Proxies append
// the peer they saw, so only the right-hand side is trustworthy; Fiber reads the
// left-most entry, which the client can forge to dodge rate limits. The address
// kept is the right-most one that is not itself a trusted proxy.
//
// It must run before anything that calls c.IP().
func ClientIP(proxies []netip.Prefix) fiber.Handler {
	trusted := func(addr netip.Addr) bool {
		for _, p := range proxies {
			if p.Contains(addr) {
				return true
			}
		}
		return false
	}
	return func(c *fiber.Ctx) error {
		if len(proxies) == 0 || !c.IsProxyTrusted() {
			return c.Next() // c.IP() is the socket address; the header is ignored
		}

		var hops []string
		for _, line := range c.Request().Header.PeekAll(fiber.HeaderXForwardedFor) {
			hops = append(hops, strings.Split(string(line), ",")...)
		}
		c.Request().Header.Del(fiber.HeaderXForwardedFor)
		for i := len(hops) - 1; i >= 0; i-- {
			addr, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
			if err != nil {
				break // nothing further left can be trusted; fall back to the proxy address
			}
			if addr = addr.Unmap(); !trusted(addr) {
				c.Request().Header.Set(fiber.HeaderXForwardedFor, addr.String())
				break
			}
		}
		return c.Next()
	}
}
