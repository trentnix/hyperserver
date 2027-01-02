// Package linkpreview fetches bounded preview metadata and images from public web addresses.
package linkpreview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"golang.org/x/net/html"
)

// Timeout bounds a preview request including redirects and response reads.
const Timeout = 5 * time.Second

// MaxHTML limits the bytes read while looking for the end of the document head.
const MaxHTML = 1024 * 1024

// PublicDialer checks all resolved addresses before dialing a preview host.
// Supply both Lookup and Dial.
type PublicDialer struct {
	Lookup func(context.Context, string, string) ([]netip.Addr, error)
	Dial   func(context.Context, string, string) (net.Conn, error)
}

// DialContext accepts ports 80 and 443. It dials checked IP addresses
// directly to avoid a second DNS lookup.
func (d PublicDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "80" && port != "443" {
		return nil, errors.New("unsupported destination port")
	}
	addresses, err := d.Lookup(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, errors.New("destination has no addresses")
	}
	for _, address := range addresses {
		if !publicPreviewAddress(address) {
			return nil, errors.New("destination is not a public address")
		}
	}
	for _, address := range addresses {
		var connection net.Conn
		connection, err = d.Dial(ctx, network, net.JoinHostPort(address.Unmap().String(), port))
		if err == nil {
			return connection, nil
		}
	}
	return nil, err
}

func publicPreviewAddress(address netip.Addr) bool {
	address = address.Unmap()
	if !address.IsGlobalUnicast() || address.IsPrivate() || address.IsLinkLocalUnicast() {
		return false
	}
	// Include special-use ranges that IsGlobalUnicast considers unicast.
	for _, prefix := range [...]string{
		"0.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
	} {
		if netip.MustParsePrefix(prefix).Contains(address) {
			return false
		}
	}
	return address.Is4() || netip.MustParsePrefix("2000::/3").Contains(address)
}

// NewClient builds a preview client with [PublicDialer] and no proxy.
// It follows at most three redirects and rejects HTTPS downgrades.
func NewClient() *http.Client {
	dialer := PublicDialer{net.DefaultResolver.LookupNetIP, (&net.Dialer{Timeout: 3 * time.Second}).DialContext}
	return &http.Client{
		Timeout: Timeout,
		Transport: &http.Transport{
			DialContext: dialer.DialContext, DisableKeepAlives: true,
			TLSHandshakeTimeout: 2 * time.Second, ResponseHeaderTimeout: 3 * time.Second,
			MaxResponseHeaderBytes: 64 * 1024,
		},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("too many redirects")
			}
			if _, err := writing.LinkURL(request.URL.String()); err != nil {
				return err
			}
			if via[len(via)-1].URL.Scheme == "https" && request.URL.Scheme != "https" {
				return errors.New("insecure redirect")
			}
			return nil
		},
	}
}

func openLinkResponse(ctx context.Context, client *http.Client, raw, accept string) (*http.Response, error) {
	u, err := writing.LinkURL(raw)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", "HyperServer-LinkPreview/1.0")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, errors.New("unexpected response")
	}
	return response, nil
}

// FetchBytes returns the response body, final URL and declared content type.
// It requires HTTP 200 and rejects bodies larger than limit bytes. Use
// [NewClient] to enforce address and redirect checks.
func FetchBytes(ctx context.Context, client *http.Client, raw, accept string, limit int64) ([]byte, *url.URL, string, error) {
	response, err := openLinkResponse(ctx, client, raw, accept)
	if err != nil {
		return nil, nil, "", err
	}
	defer response.Body.Close()
	if response.ContentLength > limit {
		return nil, nil, "", errors.New("unexpected or oversized response")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, nil, "", errors.New("unable to read response within its limit")
	}
	return data, response.Request.URL, response.Header.Get("Content-Type"), nil
}

// FetchHead returns the UTF-8 HTML prefix through the end of the head or
// start of the body, along with the final URL. Use [NewClient] for untrusted URLs.
func FetchHead(ctx context.Context, client *http.Client, raw string) ([]byte, *url.URL, error) {
	response, err := openLinkResponse(ctx, client, raw, "text/html, application/xhtml+xml")
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	kind, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if kind != "text/html" && kind != "application/xhtml+xml" {
		return nil, nil, errors.New("unexpected content type")
	}
	reader := &io.LimitedReader{R: response.Body, N: MaxHTML + 1}
	tokens := html.NewTokenizer(reader)
	var head bytes.Buffer
	for {
		kind := tokens.Next()
		if reader.N == 0 {
			return nil, nil, errors.New("metadata exceeds its limit")
		}
		if kind == html.ErrorToken {
			if tokens.Err() != io.EOF {
				return nil, nil, tokens.Err()
			}
			break
		}
		head.Write(tokens.Raw())
		if token := tokens.Token(); kind == html.EndTagToken && token.Data == "head" || kind == html.StartTagToken && token.Data == "body" {
			break
		}
	}
	if !utf8.Valid(head.Bytes()) {
		return nil, nil, writing.Error("This page uses an unsupported text encoding. Enter the details yourself.")
	}
	return head.Bytes(), response.Request.URL, nil
}
