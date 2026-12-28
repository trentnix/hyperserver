package analytics

import (
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestReferringDomain(t *testing.T) {
	for referrer, want := range map[string]string{
		"https://m.News.Example.org:443/private?q=secret#fragment": "example.org",
		"https://reader.example.co.uk/page":                        "example.co.uk",
		"https://blog.example.com/article":                         "",
		"https://example.com/article":                              "",
		"https://192.0.2.1/private":                                "",
		"https://localhost/path":                                   "",
		"https://a..example.net/path":                              "",
		"https://admin:token@example.net/":                         "",
		"//external.example.org/path":                              "",
		"file:///example.net":                                      "",
		"":                                                         "",
	} {
		r := httptest.NewRequest("GET", "https://blog.example.com/posts", nil)
		r.Header.Set("Referer", referrer)
		if got := referringDomain(r); got != want {
			t.Errorf("referringDomain(%q) = %q, want %q", referrer, got, want)
		}
	}
}

func TestClassifier(t *testing.T) {
	// Minimal synthetic MaxMind database. One 24-bit node sends the lower
	// half of IPv4 to a country record and leaves the other half unmapped.
	path := filepath.Join(t.TempDir(), "country.mmdb")
	data := []byte{0, 0, 17, 0, 0, 1}
	data = append(data, make([]byte, 16)...)
	data = append(data, "\xe1\x47country\xe1\x48iso_code\x42CA"...)
	data = append(data, "\xab\xcd\xefMaxMind.com"...)
	data = append(data, "\xe5\x4anode_count\xc1\x01\x4brecord_size\xa1\x18\x4aip_version\xa1\x04"...)
	data = append(data, "\x5bbinary_format_major_version\xa1\x02\x4ddatabase_type\x50GeoLite2-Country"...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := openClassifier(path, []string{"192.0.2.0/24", "2001:db8::/32"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.close(); err != nil {
			t.Error(err)
		}
	})
	for ip, want := range map[string]string{"8.8.8.8": "CA", "192.0.2.8": "Unknown", "127.0.0.1": "Unknown", "10.0.0.1": "Unknown"} {
		if got := c.country(netip.MustParseAddr(ip)); got != want {
			t.Errorf("country(%s) = %q, want %q", ip, got, want)
		}
	}
	if !c.bot(netip.MustParseAddr("192.0.2.8"), "Mozilla/5.0") || !c.bot(netip.MustParseAddr("2001:db8::1"), "") || !c.bot(netip.Addr{}, "DuckDuckBot/1.0") || c.bot(netip.MustParseAddr("8.8.8.8"), "Mozilla/5.0") {
		t.Fatal("incorrect bot classification")
	}
	if _, err := openClassifier("", []string{"0.0.0.0/0"}); err == nil {
		t.Fatal("accepted a crawler range matching all IPv4 traffic")
	}
	if _, err := openClassifier(path+".missing", nil); err == nil {
		t.Fatal("accepted a missing GeoIP database")
	}
}
