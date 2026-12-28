package analytics

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/oschwald/maxminddb-golang/v2"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

type classifier struct {
	geo      *maxminddb.Reader
	crawlers []netip.Prefix
}

func openClassifier(geoPath string, ranges []string) (classifier, error) {
	var c classifier
	for _, value := range ranges {
		prefix, err := netip.ParsePrefix(value)
		if err != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() {
			return c, errors.New("analytics.crawlerRanges must contain valid IPv4 or IPv6 CIDRs with nonzero prefix lengths")
		}
		c.crawlers = append(c.crawlers, prefix.Masked())
	}
	if geoPath != "" {
		geo, err := maxminddb.Open(geoPath)
		if err != nil {
			return c, fmt.Errorf("open analytics.geoIP: %w", err)
		}
		if kind := geo.Metadata.DatabaseType; kind != "GeoLite2-Country" && kind != "GeoIP2-Country" {
			return c, errors.Join(errors.New("analytics.geoIP must be a GeoLite2-Country or GeoIP2-Country database"), geo.Close())
		}
		c.geo = geo
	}
	return c, nil
}

func (c classifier) close() error {
	if c.geo != nil {
		return c.geo.Close()
	}
	return nil
}

func (c classifier) bot(ip netip.Addr, agent string) bool {
	for _, prefix := range c.crawlers {
		if prefix.Contains(ip) {
			return true
		}
	}
	// Treat obvious user agents as likely automation, not verified identities.
	agent = strings.ToLower(agent)
	for _, marker := range []string{"bot/", "googlebot", "bingbot", "crawler", "spider", "slurp", "facebookexternalhit", "headlesschrome", "curl/", "wget/", "python-requests/"} {
		if strings.Contains(agent, marker) {
			return true
		}
	}
	return false
}

func (c classifier) country(ip netip.Addr) string {
	if c.geo == nil || !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return unknownCountry
	}
	var code string
	if err := c.geo.Lookup(ip).DecodePath(&code, "country", "iso_code"); err == nil && len(code) == 2 &&
		code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z' {
		return code
	}
	return unknownCountry
}

func referringDomain(r *http.Request) string {
	value := r.Referer()
	if value == "" || len(value) > 4096 {
		return ""
	}
	ref, err := url.Parse(value)
	if err != nil || ref.User != nil || (ref.Scheme != "http" && ref.Scheme != "https") {
		return ""
	}
	domain := registrableDomain(ref.Hostname())
	site := (&url.URL{Host: r.Host}).Hostname()
	if domain == registrableDomain(site) {
		return ""
	}
	return strings.Clone(domain)
}

func registrableDomain(host string) string {
	if len(host) > 254 {
		return ""
	}
	ascii, err := idna.Lookup.ToASCII(strings.TrimSuffix(host, "."))
	if err != nil || len(ascii) > 253 || strings.HasPrefix(ascii, ".") || strings.Contains(ascii, "..") {
		return ""
	}
	tld := ascii[strings.LastIndex(ascii, ".")+1:]
	if _, icann := publicsuffix.PublicSuffix(tld); !icann {
		return ""
	}
	domain, _ := publicsuffix.EffectiveTLDPlusOne(ascii)
	return domain
}
