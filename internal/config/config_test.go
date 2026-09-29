package config

import "testing"

func TestLoadRejectsIncompleteBOS(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "bos")
	t.Setenv("BOS_ACCESS_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected incomplete BOS error")
	}
}

func TestLoadUsesRequiredBOSRoots(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "local")
	t.Setenv("DATABASE_DSN", "fixture")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.BOSAvatarPrefix != "avatar" || c.BOSUploadPrefix != "uploads" || c.BOSResultPrefix != "result" {
		t.Fatalf("unexpected roots: %#v", c)
	}
}

func TestLoadRejectsLegacyNestedUploadRoot(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "local")
	t.Setenv("DATABASE_DSN", "fixture")
	t.Setenv("BOS_UPLOAD_PREFIX", "mirror/uploads")
	if _, err := Load(); err == nil {
		t.Fatal("expected nested BOS root to be rejected")
	}
}
