package linkpreview

import (
	"bytes"
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// Metadata holds the final destination and untrusted preview text.
type Metadata struct{ URL, Title, Description, SiteName string }

// ParseMetadata extracts preview text and the optional og:image value.
// It uses destination as the link URL and ignores document base URLs and og:url.
func ParseMetadata(data []byte, destination *url.URL) (Metadata, string) {
	link := Metadata{URL: destination.String()}
	values := make(map[string]string)
	tokens := html.NewTokenizer(bytes.NewReader(data))
	inTitle := false
	var title strings.Builder
parse:
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			break parse
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			if token.Data == "body" {
				break parse
			}
			if token.Data == "title" {
				inTitle = true
			}
			if token.Data == "meta" {
				var name, value string
				for _, attr := range token.Attr {
					if attr.Key == "property" || attr.Key == "name" {
						name = strings.ToLower(strings.TrimSpace(attr.Val))
					}
					if attr.Key == "content" {
						value = strings.TrimSpace(attr.Val)
					}
				}
				switch name {
				case "og:title", "og:description", "description", "og:site_name", "og:image":
					if values[name] == "" {
						values[name] = value
					}
				}
			}
		case html.TextToken:
			if inTitle {
				title.Write(tokens.Text())
			}
		case html.EndTagToken:
			token := tokens.Token()
			if token.Data == "title" {
				inTitle = false
			}
			if token.Data == "head" {
				break parse
			}
		}
	}
	link.Title = metadataText(values["og:title"], 240)
	if link.Title == "" {
		link.Title = metadataText(title.String(), 240)
	}
	if link.Title == "" {
		link.Title = destination.Hostname()
	}
	link.Description = metadataText(values["og:description"], 1000)
	if link.Description == "" {
		link.Description = metadataText(values["description"], 1000)
	}
	link.SiteName = metadataText(values["og:site_name"], 200)
	return link, values["og:image"]
}

func metadataText(value string, limit int) string {
	value = strings.Join(strings.Fields(strings.ToValidUTF8(value, "")), " ")
	if utf8.RuneCountInString(value) > limit {
		value = string([]rune(value)[:limit])
	}
	return value
}
