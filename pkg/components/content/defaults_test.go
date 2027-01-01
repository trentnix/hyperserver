package content

import (
	"strings"
	"testing"
)

func TestRenderingDefaultsHaveOneOwner(t *testing.T) {
	for _, second := range []string{"site", "other"} {
		t.Run(second, func(t *testing.T) {
			cm := NewManager()
			if err := cm.ApplyDefaults("site", func(cm *Manager) { cm.AuthURL = "/login" }); err != nil {
				t.Fatal(err)
			}
			cm.AuthURL = "/custom-login"
			called := false
			err := cm.ApplyDefaults(second, func(*Manager) { called = true })
			if err == nil || !strings.Contains(err.Error(), `already owned by "site"`) || called || cm.AuthURL != "/custom-login" {
				t.Fatalf("conflicting policy changed overrides: error=%v called=%t url=%q", err, called, cm.AuthURL)
			}
		})
	}
}

func TestRenderingDefaultsRejectInvalidSetup(t *testing.T) {
	for _, owner := range []string{"", " "} {
		cm := NewManager()
		if err := cm.ApplyDefaults(owner, func(*Manager) { t.Fatal("invalid setup called configure") }); err == nil {
			t.Fatal("accepted empty owner")
		}
		if err := cm.ApplyDefaults("valid", func(*Manager) {}); err != nil {
			t.Fatal("invalid setup claimed ownership:", err)
		}
	}
	cm := NewManager()
	if err := cm.ApplyDefaults("site", nil); err == nil {
		t.Fatal("accepted nil configure")
	}
	if err := cm.ApplyDefaults("site", func(*Manager) {}); err != nil {
		t.Fatal(err)
	}
	if err := (*Manager)(nil).ApplyDefaults("site", func(*Manager) {}); err == nil {
		t.Fatal("accepted nil content manager")
	}
}
