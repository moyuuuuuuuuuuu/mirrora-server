package config

import "testing"

func TestIdentityWorkflowsOverrideOnlySupportedModules(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "local")
	t.Setenv("DATABASE_DSN", "fixture")
	t.Setenv("COZE_STUDIO_EDITOR_WORKFLOW_ID", "legacy")
	t.Setenv("COZE_IDENTITY_EDITOR_WORKFLOW_ID", "identity-editor")
	t.Setenv("COZE_IDENTITY_TRYON_WORKFLOW_ID", "identity-tryon")
	t.Setenv("COZE_SKIN_WORKFLOW_ID", "skin")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, module := range []string{"hair", "makeup", "outfit", "accessories", "tryon"} {
		want := "identity-editor"
		if module == "tryon" {
			want = "identity-tryon"
		}
		if c.WorkflowIDs[module] != want || !c.IdentityModules[module] {
			t.Fatalf("identity routing missing for %s", module)
		}
	}
	if c.IdentityModules["skin"] || c.WorkflowIDs["skin"] != "skin" {
		t.Fatal("skin contract changed")
	}
}

func TestStudioEditorOverridesOnlyEditingModules(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "local")
	t.Setenv("DATABASE_DSN", "fixture")
	t.Setenv("COZE_STUDIO_EDITOR_WORKFLOW_ID", "studio")
	t.Setenv("COZE_SKIN_WORKFLOW_ID", "skin")
	t.Setenv("COZE_TRYON_WORKFLOW_ID", "tryon")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, module := range []string{"hair", "makeup", "outfit", "accessories"} {
		if c.WorkflowIDs[module] != "studio" {
			t.Fatalf("%s is not routed to editor", module)
		}
	}
	if c.WorkflowIDs["skin"] != "skin" || c.WorkflowIDs["tryon"] != "tryon" {
		t.Fatal("specialized contracts overridden")
	}
}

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
