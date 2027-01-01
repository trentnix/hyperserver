package linkpreview

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestLinkDestinations(t *testing.T) {
	for _, raw := range []string{"file:///etc/passwd", "javascript:alert(1)", "//example.com", "https://user:secret@example.com/", "https://example.com:8443/", "http://example.com:/", "http://[fe80::1%25eth0]/", "https://", "https://example.com/" + strings.Repeat("a", 2048)} {
		if _, err := writing.LinkURL(raw); err == nil {
			t.Errorf("accepted invalid URL %q", raw)
		}
	}
	for _, ip := range []string{"0.1.2.3", "10.0.0.1", "100.100.100.200", "127.0.0.1", "169.254.169.254", "172.16.0.1", "192.168.1.1", "192.0.0.1", "192.0.2.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "240.0.0.1", "::", "::1", "::ffff:127.0.0.1", "fc00::1", "fe80::1", "64:ff9b::7f00:1", "2001:db8::1", "2002:7f00:1::", "3fff::1"} {
		if publicPreviewAddress(netip.MustParseAddr(ip)) {
			t.Errorf("accepted nonpublic address %s", ip)
		}
	}
	for _, ip := range []string{"93.184.216.34", "8.8.8.8", "::ffff:8.8.8.8", "2606:4700:4700::1111"} {
		if !publicPreviewAddress(netip.MustParseAddr(ip)) {
			t.Errorf("rejected public address %s", ip)
		}
	}
	for _, ips := range [][]netip.Addr{{netip.MustParseAddr("127.0.0.1")}, {netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("::1")}, nil} {
		dialer := PublicDialer{
			Lookup: func(context.Context, string, string) ([]netip.Addr, error) { return ips, nil },
			Dial: func(context.Context, string, string) (net.Conn, error) {
				t.Fatal("blocked destination reached the dialer")
				return nil, nil
			},
		}
		if _, err := dialer.DialContext(t.Context(), "tcp", "example.com:80"); err == nil {
			t.Fatal("unsafe DNS result accepted", ips)
		}
	}
	lookups := 0
	dialer := PublicDialer{
		Lookup: func(context.Context, string, string) ([]netip.Addr, error) {
			lookups++
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
		},
		Dial: func(_ context.Context, _, address string) (net.Conn, error) {
			if address != "8.8.8.8:443" {
				t.Fatal("dial did not pin the validated address", address)
			}
			return nil, errors.New("test dial")
		},
	}
	dialer.DialContext(t.Context(), "tcp", "example.com:443")
	if lookups != 1 {
		t.Fatal("connection performed another DNS lookup")
	}
}

func TestLinkMetadata(t *testing.T) {
	u, _ := url.Parse("https://example.test/article")
	link, image := ParseMetadata([]byte(`<head><title>Fallback &amp; title</title><meta name="description" content="Fallback description"><meta property="og:title" content="Chosen &lt;title&gt;"><meta property="og:description" content="  Chosen description  "><meta property="og:site_name" content="A site"><meta property="og:image" content="../picture.png"><meta property="og:url" content="https://attacker.test/"></head><body><meta property="og:title" content="Ignored"></body>`), u)
	if link.URL != u.String() || link.Title != "Chosen <title>" || link.Description != "Chosen description" || link.SiteName != "A site" || image != "../picture.png" {
		t.Fatal("incorrect metadata", link, image)
	}
	link, _ = ParseMetadata([]byte(`<title>Fallback &amp; title</title><meta name="description" content="Fallback description">`), u)
	if link.Title != "Fallback & title" || link.Description != "Fallback description" {
		t.Fatal("missing HTML fallback", link)
	}
	if got := metadataText(strings.Repeat("界", 300), 240); len([]rune(got)) != 240 {
		t.Fatal("metadata limits must count characters")
	}
}

func TestLinkFetchBudget(t *testing.T) {
	var budget Budget
	now := time.Now()
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() { budget.Allow("same-author", now) })
	}
	group.Wait()
	if budget.windows["same-author"].count != 10 || budget.Allow("same-author", now) || !budget.Allow("another-author", now) || !budget.Allow("same-author", now.Add(time.Minute)) {
		t.Fatal("per-author budget did not expire independently")
	}
	budget.windows = make(map[string]budgetWindow)
	for i := range 1024 {
		budget.windows[strconv.Itoa(i)] = budgetWindow{until: now.Add(time.Minute)}
	}
	if budget.Allow("extra", now) || len(budget.windows) != 1024 {
		t.Fatal("budget did not enforce its account bound")
	}
}
