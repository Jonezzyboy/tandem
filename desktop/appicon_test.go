package main

import "testing"

func TestAppIcons(t *testing.T) {
	for _, icon := range (&App{}).AppIcons() {
		if icon.SVG == "" {
			t.Errorf("icon %q has no artwork", icon.ID)
		}
	}
	if s := normalize(Settings{AppIcon: "gone"}); s.AppIcon != "" {
		t.Errorf("unknown icon kept as %q", s.AppIcon)
	}
	if s := normalize(Settings{Theme: "graphite", AppIcon: "brutal"}); s.AppIcon != "brutal" {
		t.Errorf("icon changed to %q", s.AppIcon)
	}
}
