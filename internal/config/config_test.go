package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := []struct {
		in   Settings
		want int
	}{
		{Settings{LegacyRefreshSeconds: 180}, 3},
		{Settings{LegacyRefreshSeconds: 30}, 1},
		{Settings{}, DefaultRefreshMinutes},
		{Settings{RefreshMinutes: 500}, MaxRefreshMinutes},
		{Settings{RefreshMinutes: 5, LegacyRefreshSeconds: 30}, 5},
	}
	for _, c := range cases {
		got := Normalize(c.in)
		if got.RefreshMinutes != c.want || got.LegacyRefreshSeconds != 0 {
			t.Errorf("Normalize(%+v) = %+v, want %d minutes", c.in, got, c.want)
		}
	}
}

func TestLoadBrokenFileGivesDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "usage-stats"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "usage-stats", "config.json"), []byte(`{"settings":{"refreshMinutes":0,`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err == nil || s == nil {
		t.Fatalf("store %v, err %v", s, err)
	}
	if got := s.Settings().RefreshMinutes; got != DefaultRefreshMinutes {
		t.Errorf("refresh %d, want the default", got)
	}
}
