package config

import (
	"strings"
	"testing"
)

func TestMailGatewayConfigurationIsValidatedWithoutSMTP(t *testing.T) {
	t.Setenv("DATABASE_DSN", "fixture")
	t.Setenv("STORAGE_DRIVER", "local")
	t.Setenv("MAIL_GATEWAY_URL", "https://mail.example.test/v1/send")
	t.Setenv("MAIL_PROJECT_TOKEN", strings.Repeat("a", 43))
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAIL_PROJECT_TOKEN", "")
	if _, err := Load(); err == nil {
		t.Fatal("incomplete mail gateway configuration accepted")
	}
}

func TestFixedBodyWorkflowRequiresNativeMode(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "local")
	t.Setenv("DATABASE_DSN", "fixture")
	t.Setenv("COZE_FIXED_BODY_WORKFLOW_ID", "pose-conditioned")
	t.Setenv("COZE_FIXED_BASE_NATIVE_FILES", "false")
	if _, err := Load(); err == nil {
		t.Fatal("body workflow accepted without native image contract")
	}
	t.Setenv("COZE_FIXED_BASE_NATIVE_FILES", "true")
	t.Setenv("COZE_FIXED_BASE_WORKFLOW_ID", "fixed")
	t.Setenv("COZE_API_TOKEN", "fixture")
	c, err := Load()
	if err != nil || c.CozeFixedBodyWorkflow != "pose-conditioned" {
		t.Fatal(c.CozeFixedBodyWorkflow, err)
	}
}

func TestNativeFileModeRequiresExplicitMatchingWorkflow(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "local")
	t.Setenv("DATABASE_DSN", "fixture")
	t.Setenv("COZE_FIXED_BASE_NATIVE_FILES", "invalid")
	if _, err := Load(); err == nil {
		t.Fatal("invalid native mode accepted")
	}
	t.Setenv("COZE_FIXED_BASE_NATIVE_FILES", "true")
	t.Setenv("COZE_FIXED_BASE_WORKFLOW_ID", "")
	t.Setenv("COZE_API_TOKEN", "fixture")
	if _, err := Load(); err == nil {
		t.Fatal("native mode without workflow accepted")
	}
	t.Setenv("COZE_FIXED_BASE_WORKFLOW_ID", "native-fixture")
	c, err := Load()
	if err != nil || !c.CozeFixedBaseNativeFiles {
		t.Fatal(err)
	}
	t.Setenv("COZE_FIXED_BASE_NATIVE_FILES", "")
	c, err = Load()
	if err != nil || c.CozeFixedBaseNativeFiles {
		t.Fatal("legacy default changed", err)
	}
}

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
