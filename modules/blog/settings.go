package blog

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/routing"
	"gopkg.in/yaml.v3"
)

const (
	defaultRSSPostLimit        = 50
	defaultFileStorageLimitMiB = 1024
)

func defaultSettings() *Settings {
	return &Settings{InviteExpiration: 7 * 24 * time.Hour, RSSPostLimit: defaultRSSPostLimit, FileStorageLimitMiB: defaultFileStorageLimitMiB}
}

// Settings is loaded from modules/blog/config.yaml during module initialization.
type Settings struct {
	AdminEmail       string        `yaml:"adminEmail"`
	MultiUser        bool          `yaml:"multiUser"`
	InviteExpiration time.Duration `yaml:"inviteExpiration"`

	// TimeZone is the IANA time zone for author-entered times. It defaults to UTC.
	TimeZone string `yaml:"timeZone"`

	// EmbedOrigins lists HTTPS origins that the Embed component can frame.
	EmbedOrigins []string `yaml:"embedOrigins"`

	// RecentPostCount limits sidebar and footer links, not the full archive.
	RecentPostCount int `yaml:"recentPostCount"`

	// RSSPostLimit limits feed entries. Zero includes all published posts.
	RSSPostLimit int `yaml:"rssPostLimit"`
	// CachePublicResponses enables in-process caching of anonymous reading pages.
	CachePublicResponses bool `yaml:"cachePublicResponses"`
	// FileStorageLimitMiB caps image bundles, downloads, PDFs, and audio stored by the site.
	FileStorageLimitMiB int64 `yaml:"fileStorageLimitMiB"`

	// UploadsDirectory holds uploaded images and files, relative to the application configuration directory.
	UploadsDirectory string `yaml:"uploadsDirectory"`

	// AssetsDirectory optionally serves application-owned files at /local-assets/{name}.
	// The directory must exist. Relative paths use the application configuration directory.
	AssetsDirectory string `yaml:"assetsDirectory"`

	Storage struct {
		Provider   string `yaml:"provider"`
		Connection string `yaml:"connection"`
	} `yaml:"storage"`
}

// UnmarshalYAML rejects fractional limits instead of letting YAML truncate them.
// The callback preserves the caller's strict field validation.
func (s *Settings) UnmarshalYAML(unmarshal func(any) error) error {
	var fields map[string]yaml.Node
	if err := unmarshal(&fields); err != nil {
		return err
	}
	for _, key := range []string{"rssPostLimit", "fileStorageLimitMiB"} {
		if value, ok := fields[key]; ok && value.ShortTag() != "!!int" {
			return fmt.Errorf("yaml: line %d: blog.%s must be an integer", value.Line, key)
		}
	}
	type plain Settings
	return unmarshal((*plain)(s))
}

func (m *module) applySettings() error {
	if m.settings == nil {
		return errors.New("blog requires settings")
	}
	if !form.ValidEmail(m.settings.AdminEmail) {
		return errors.New("blog.adminEmail must be a valid email address")
	}
	if m.settings.RecentPostCount < 1 {
		return errors.New("blog.recentPostCount must be greater than zero")
	}
	if m.settings.RSSPostLimit < 0 {
		return errors.New("blog.rssPostLimit must be zero or greater")
	}
	if m.settings.FileStorageLimitMiB < 1 || m.settings.FileStorageLimitMiB > math.MaxInt64/routing.MiB {
		return errors.New("blog.fileStorageLimitMiB must be a positive integer that fits in bytes")
	}
	if m.settings.MultiUser && m.settings.InviteExpiration <= 0 {
		return errors.New("blog.inviteExpiration must be greater than zero")
	}
	location := time.UTC
	if m.settings.TimeZone != "" {
		var err error
		location, err = writing.LoadTimeZone(m.settings.TimeZone)
		if err != nil {
			return fmt.Errorf("blog.timeZone must name an IANA time zone: %w", err)
		}
	}
	origins, err := components.ParseEmbedOrigins(m.settings.EmbedOrigins)
	if err != nil {
		return err
	}
	m.location, m.embedOrigins = location, origins
	return nil
}
