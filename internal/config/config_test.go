package config

import "testing"

func TestLoadRejectsIncompleteBOS(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "bos")
	t.Setenv("BOS_ACCESS_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected incomplete BOS error")
	}
}
