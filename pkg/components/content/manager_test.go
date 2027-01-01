package content

import (
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"
)

func TestManagerTemplatePaths(t *testing.T) {
	first := fstest.MapFS{"old.html": {Data: []byte("old")}}
	second := fstest.MapFS{"new.html": {Data: []byte("new")}}
	for _, tc := range []struct {
		name          string
		add, register func(*Manager, string, fs.FS, ...string)
		paths         func(*Manager) map[string][]TemplatePath
	}{
		{"layouts", (*Manager).AddLayout, (*Manager).RegisterLayouts, func(c *Manager) map[string][]TemplatePath { return c.Layouts }},
		{"contents", (*Manager).AddContent, (*Manager).RegisterContents, func(c *Manager) map[string][]TemplatePath { return c.Contents }},
		{"components", (*Manager).AddComponent, (*Manager).RegisterComponents, func(c *Manager) map[string][]TemplatePath { return c.Components }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cm := NewManager()
			tc.add(cm, "custom", first)
			if len(tc.paths(cm)) != 0 {
				t.Fatal("adding no names created a response-type entry")
			}
			want := make(map[string][]TemplatePath)
			for _, kind := range []string{PageType, HTMXType, "custom"} {
				tc.add(cm, kind, first, "old.html")
				names := []string{"new.html", "next.html"}
				tc.add(cm, kind, second, names...)
				names[0] = "changed.html"
				tc.add(cm, kind, first)
				want[kind] = []TemplatePath{
					{FS: first, Path: "old.html"},
					{FS: second, Path: "new.html"},
					{FS: second, Path: "next.html"},
				}
				if got := tc.paths(cm); !reflect.DeepEqual(got, want) {
					t.Fatalf("append to %q = %#v, want %#v", kind, got, want)
				}
			}

			tc.register(cm, PageType, second, "new.html", "next.html")
			want[PageType] = []TemplatePath{{FS: second, Path: "new.html"}, {FS: second, Path: "next.html"}}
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
