package blog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/config"
)

// TestRSSPostLimitSettings exercises defaults, strict YAML decoding, and startup validation.
func TestRSSPostLimitSettings(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		want        int
		invalid     bool
	}{
		{name: "omitted", want: 50},
		{name: "positive", input: "rssPostLimit: 7\n", want: 7},
		{name: "alias", input: "rssPostLimit: *count\n", want: 10},
		{name: "merged", input: "<<: {rssPostLimit: 7}\n", want: 7},
		{name: "unlimited", input: "rssPostLimit: 0\n"},
		{name: "negative", input: "rssPostLimit: -1\n", invalid: true},
		{name: "fraction", input: "rssPostLimit: 2.5\n", invalid: true},
		{name: "float", input: "rssPostLimit: 2.0\n", invalid: true},
		{name: "merged fraction", input: "<<: {rssPostLimit: 2.5}\n", invalid: true},
		{name: "exponent", input: "rssPostLimit: 2e1\n", invalid: true},
		{name: "text", input: "rssPostLimit: unlimited\n", invalid: true},
		{name: "quoted integer", input: "rssPostLimit: '5'\n", invalid: true},
		{name: "boolean", input: "rssPostLimit: true\n", invalid: true},
		{name: "null", input: "rssPostLimit: null\n", invalid: true},
		{name: "empty", input: "rssPostLimit:\n", invalid: true},
		{name: "list", input: "rssPostLimit: [5]\n", invalid: true},
		{name: "mapping", input: "rssPostLimit: {count: 5}\n", invalid: true},
		{name: "overflow", input: "rssPostLimit: 99999999999999999999\n", invalid: true},
		{name: "unknown field", input: "rssPostLimit: 5\nrssPostLimt: 5\n", invalid: true},
		{name: "unknown nested field", input: "storage: {unknown: value}\n", invalid: true},
		{name: "duplicate", input: "rssPostLimit: 5\nrssPostLimit: 6\n", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site := &Site{}
			descriptor, err := site.Configure(assemblyApplication())
			if err != nil {
				t.Fatal(err)
			}
			m := descriptor.New().(*module)
			path := filepath.Join(t.TempDir(), "config.yaml")
			input := "adminEmail: admin@example.com\nrecentPostCount: &count 10\n" + tc.input
			if err := os.WriteFile(path, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}
			_, err = config.LoadModuleFile(path, m.Configuration())
			if err == nil && m.settings.RSSPostLimit < 0 {
				// A negative limit must fail before accessing application resources.
				err = m.Init(t.Context(), nil)
				if err == nil || !strings.Contains(err.Error(), "blog.rssPostLimit") {
					t.Fatalf("negative RSS limit: %v", err)
				}
			}
			if (err != nil) != tc.invalid {
				t.Fatalf("error=%v, invalid=%v", err, tc.invalid)
			}
			if !tc.invalid && m.settings.RSSPostLimit != tc.want {
				t.Fatalf("rssPostLimit=%d, want %d", m.settings.RSSPostLimit, tc.want)
			}
		})
	}
}

func TestInvalidSiteTimeZone(t *testing.T) {
	for _, name := range []string{"Local", "America/Unknown"} {
		t.Run(name, func(t *testing.T) {
			site := &Site{}
			descriptor, err := site.Configure(assemblyApplication())
			if err != nil {
				t.Fatal(err)
			}
			m := descriptor.New().(*module)
			m.settings.AdminEmail, m.settings.RecentPostCount, m.settings.TimeZone = "admin@example.com", 10, name
			if err := m.Init(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "blog.timeZone") {
				t.Fatalf("expected startup to reject %q, got %v", name, err)
			}
		})
	}
}

func TestFileStorageLimitSettings(t *testing.T) {
	for _, tc := range []struct {
		name, setting string
		want          int64
		invalid       bool
	}{
		{name: "omitted", want: 1024},
		{name: "configured", setting: "fileStorageLimitMiB: 1536\n", want: 1536},
		{name: "zero", setting: "fileStorageLimitMiB: 0\n", invalid: true},
		{name: "negative", setting: "fileStorageLimitMiB: -1\n", invalid: true},
		{name: "fraction", setting: "fileStorageLimitMiB: 1.5\n", invalid: true},
		{name: "null", setting: "fileStorageLimitMiB: null\n", invalid: true},
		{name: "overflow in bytes", setting: "fileStorageLimitMiB: 8796093022208\n", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			descriptor, err := (&Site{}).Configure(assemblyApplication())
			if err != nil {
				t.Fatal(err)
			}
			m := descriptor.New().(*module)
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte("adminEmail: admin@example.com\nrecentPostCount: 10\n"+tc.setting), 0600); err != nil {
				t.Fatal(err)
			}
			_, err = config.LoadModuleFile(path, m.Configuration())
			if tc.invalid {
				if err == nil {
					err = m.Init(t.Context(), nil)
					if err == nil || !strings.Contains(err.Error(), "blog.fileStorageLimitMiB") {
						t.Fatalf("expected a file storage limit error, got %v", err)
					}
				} else if !strings.Contains(err.Error(), "line 3: module configuration: invalid value") {
					t.Fatalf("expected a YAML validation error on the quota line, got %v", err)
				}
			} else if err != nil || m.settings.FileStorageLimitMiB != tc.want {
				t.Fatalf("fileStorageLimitMiB=%d, want %d, error=%v", m.settings.FileStorageLimitMiB, tc.want, err)
			}
		})
	}
}

// TestRecentPostCountRequired rejects missing, zero, and negative counts at startup.
func TestRecentPostCountRequired(t *testing.T) {
	for _, count := range []int{0, -1} {
		m := &module{access: &Access{}, settings: &Settings{AdminEmail: "trentnix@gmail.com", RecentPostCount: count}}
		// Invalid settings must fail before accessing application services or storage.
		err := m.Init(t.Context(), nil)
		if err == nil || err.Error() != "blog.recentPostCount must be greater than zero" {
			t.Errorf("count=%d: got %v", count, err)
		}
	}
}
