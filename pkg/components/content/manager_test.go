package content

import (
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"
)

func TestManagerAddsTemplatePaths(t *testing.T) {
	first := fstest.MapFS{"first.html": {Data: []byte("first")}}
	second := fstest.MapFS{"second.html": {Data: []byte("second")}}
	for _, tc := range []struct {
		name  string
		kind  string
		add   func(*Manager, fs.FS, ...string)
		paths func(*Manager) map[string][]TemplatePath
	}{
		{"custom layouts", "custom",
			func(c *Manager, files fs.FS, names ...string) { c.AddLayout("custom", files, names...) },
			func(c *Manager) map[string][]TemplatePath { return c.Layouts }},
		{"page layouts", PageType, (*Manager).AddPageLayout, func(c *Manager) map[string][]TemplatePath { return c.Layouts }},
		{"htmx layouts", HtmxType, (*Manager).AddHtmxLayout, func(c *Manager) map[string][]TemplatePath { return c.Layouts }},
		{"custom contents", "custom",
			func(c *Manager, files fs.FS, names ...string) { c.AddContent("custom", files, names...) },
			func(c *Manager) map[string][]TemplatePath { return c.Contents }},
		{"page contents", PageType, (*Manager).AddPageContent, func(c *Manager) map[string][]TemplatePath { return c.Contents }},
		{"htmx contents", HtmxType, (*Manager).AddHtmxContent, func(c *Manager) map[string][]TemplatePath { return c.Contents }},
		{"custom components", "custom",
			func(c *Manager, files fs.FS, names ...string) {
				c.AddComponent("custom", files, names...)
			},
			func(c *Manager) map[string][]TemplatePath { return c.Components }},
		{"page components", PageType, (*Manager).AddPageComponent, func(c *Manager) map[string][]TemplatePath { return c.Components }},
		{"htmx components", HtmxType, (*Manager).AddHtmxComponent, func(c *Manager) map[string][]TemplatePath { return c.Components }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cm := NewManager()
			tc.add(cm, first)
			if len(tc.paths(cm)) != 0 {
				t.Fatal("adding no names created a response-type entry")
			}
			tc.add(cm, first, "first.html")
			names := []string{"second.html", "third.html"}
			tc.add(cm, second, names...)
			names[0] = "changed.html"
			tc.add(cm, first)
			want := map[string][]TemplatePath{tc.kind: {
				{FS: first, Path: "first.html"},
				{FS: second, Path: "second.html"},
				{FS: second, Path: "third.html"},
			}}
			if got := tc.paths(cm); !reflect.DeepEqual(got, want) {
				t.Fatalf("paths = %#v, want %#v", got, want)
			}
		})
	}
}

func TestManagerReplacesTemplatePaths(t *testing.T) {
	first := fstest.MapFS{"old.html": {Data: []byte("old")}}
	second := fstest.MapFS{"new.html": {Data: []byte("new")}}
	for _, tc := range []struct {
		name     string
		register func(*Manager, string, fs.FS, ...string)
		paths    func(*Manager) map[string][]TemplatePath
	}{
		{"layouts", (*Manager).RegisterLayouts, func(c *Manager) map[string][]TemplatePath { return c.Layouts }},
		{"contents", (*Manager).RegisterContents, func(c *Manager) map[string][]TemplatePath { return c.Contents }},
		{"components", (*Manager).RegisterComponents, func(c *Manager) map[string][]TemplatePath { return c.Components }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cm := NewManager()
			tc.register(cm, PageType, first, "old.html")
			tc.register(cm, HtmxType, first, "old.html")
			tc.register(cm, PageType, second, "new.html", "next.html")
			want := map[string][]TemplatePath{
				PageType: {{FS: second, Path: "new.html"}, {FS: second, Path: "next.html"}},
				HtmxType: {{FS: first, Path: "old.html"}},
			}
			if got := tc.paths(cm); !reflect.DeepEqual(got, want) {
				t.Fatalf("replacement paths = %#v, want %#v", got, want)
			}
			tc.register(cm, PageType, second)
			want[PageType] = nil
			if got := tc.paths(cm); !reflect.DeepEqual(got, want) {
				t.Fatalf("cleared paths = %#v, want %#v", got, want)
			}
		})
	}
}
