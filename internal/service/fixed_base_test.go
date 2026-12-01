package service

import (
	"context"
	"mirror/server/internal/domain"
	"mirror/server/internal/storage"
	"strings"
	"testing"
)

func TestFixedBaseDoesNotReadPreviousGeneratedBody(t *testing.T) {
	s := &Service{FixedWorkflow: "fixed", store: storage.Local{Dir: t.TempDir(), PublicBase: "http://localhost"}}
	item := &domain.Consultation{UserID: 7, Module: "tryon", PhotoURL: "http://localhost/assets/uploads/7/person/base/base.png", ParentConsultationID: "a-generated-parent", Studio: &domain.StudioContext{BaseID: "base"}}
	got, err := s.inputPhoto(context.Background(), item)
	if err != nil || got != item.PhotoURL {
		t.Fatalf("fixed source: %s %v", got, err)
	}
	if s.workflowID(item) != "fixed" {
		t.Fatal("wrong workflow")
	}
	item.Module = "pose"
	s.workflows = map[string]string{"pose": "pose-reference"}
	if s.workflowID(item) != "pose-reference" {
		t.Fatal("pose must remain independent")
	}
}

func TestPoseConditionedWorkflowOnlyRoutesClothing(t *testing.T) {
	s := &Service{FixedWorkflow: "fixed", FixedBodyWorkflow: "fixed-body", NativeFixedFiles: true, workflows: map[string]string{"pose": "correction", "skin": "skin"}}
	item := &domain.Consultation{Studio: &domain.StudioContext{BaseID: "base"}}
	for _, module := range []string{"tryon", "outfit", "hair", "makeup", "accessories", "pose", "skin"} {
		item.Module = module
		want := "fixed"
		if module == "tryon" || module == "outfit" {
			want = "fixed-body"
		}
		if module == "pose" || module == "skin" {
			want = module
			if module == "pose" {
				want = "correction"
			}
		}
		if got := s.workflowID(item); got != want {
			t.Fatalf("%s routed to %s, want %s", module, got, want)
		}
	}
	item.Module = "tryon"
	s.NativeFixedFiles = false
	if s.workflowID(item) != "fixed" {
		t.Fatal("image pose workflow used without native files")
	}
	item.Studio = nil
	s.NativeFixedFiles = true
	s.workflows["tryon"] = "legacy"
	if s.workflowID(item) != "legacy" {
		t.Fatal("legacy input routed to pose-conditioned workflow")
	}
}
func TestFixedParametersCarryFullLookAndDoNotClaimPreviousResult(t *testing.T) {
	item := &domain.Consultation{Module: "tryon", PhotoURL: "base", GarmentURL: "garment", Studio: &domain.StudioContext{Look: domain.LookState{Version: 1, Slots: map[string]domain.LookSlot{"hair": {Items: []domain.LookItem{{Name: "短发", Prompt: "自然黑色短发"}}}, "tryon": {Items: []domain.LookItem{{Name: "衬衫", AssetURL: "garment"}}}, "accessories": {Items: []domain.LookItem{{Name: "银色耳环"}}}}}}}
	params := fixedParameters(item, "base")
	prompt := params["preferences"].(string)
	for _, word := range []string{"自然黑色短发", "银色耳环", "有服装素材", "不得改变脸部"} {
		if !strings.Contains(prompt, word) {
			t.Fatalf("missing %s", word)
		}
	}
	if params["photo_url"] != "base" || params["identity_url"] != "base" || params["garment_url"] != "garment" {
		t.Fatal(params)
	}
}

func TestUpperGarmentPromptKeepsPoseAndUnderlayer(t *testing.T) {
	item := &domain.Consultation{Module: "tryon", Studio: &domain.StudioContext{EditScope: "upper"}}
	prompt := fixedParameters(item, "base")["preferences"].(string)
	for _, required := range []string{"不能改成侧身", "保留第一张已有内搭", "不得移动手臂或手"} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("missing upper-region instruction: %s", required)
		}
	}
	item.Studio.EditScope = ""
	if strings.Contains(fixedParameters(item, "base")["preferences"].(string), "上衣区域编辑约束") {
		t.Fatal("upper-region instruction leaked to unrestricted edit")
	}
}

func TestCompactBodyParametersKeepEveryStyleAndUserInstruction(t *testing.T) {
	item := &domain.Consultation{Module: "tryon", PhotoURL: "person-file", GarmentURL: "garment-file", Preferences: "保留原内搭；袖口收窄", Studio: &domain.StudioContext{EditScope: "upper", Look: domain.LookState{Version: 1, Slots: map[string]domain.LookSlot{
		"tryon":       {Items: []domain.LookItem{{Name: "西装", Prompt: "藏蓝两粒扣西装", AssetURL: "garment"}}, Refinements: []string{"保留原内搭", "袖口收窄", "袖口收窄"}},
		"hair":        {Items: []domain.LookItem{{Name: "短发", Prompt: "自然黑色短发"}}},
		"makeup":      {Tone: "自然色", Items: []domain.LookItem{{Name: "淡妆"}}},
		"accessories": {Items: []domain.LookItem{{Name: "细银项链"}}},
	}}}}
	p := fixedBodyParameters(item, "identity-file")
	prompt := p["preferences"].(string)
	for _, v := range []string{"仅换上衣", "裤鞋", "裤腰与裆线位置", "未指定穿法时", "原图扎衣", "藏蓝两粒扣西装", "保留原内搭", "自然黑色短发", "自然色", "淡妆", "细银项链"} {
		if !strings.Contains(prompt, v) {
			t.Fatal("style missing", v)
		}
	}
	if strings.Count(prompt, "袖口收窄") != 1 {
		t.Fatal("duplicate instructions expanded")
	}
	if p["photo_url"] != "person-file" || p["garment_url"] != "garment-file" || p["identity_url"] != "identity-file" {
		t.Fatal("reference roles changed")
	}
	item.Preferences = strings.Repeat("自定义要求", 400)
	if !strings.Contains(fixedBodyParameters(item, "identity-file")["preferences"].(string), item.Preferences) {
		t.Fatal("long user instructions truncated")
	}
	item.Studio.EditScope = ""
	if strings.Contains(fixedBodyParameters(item, "identity-file")["preferences"].(string), "仅换上衣") {
		t.Fatal("upper scope leaked to full")
	}
	if strings.Contains(fixedBodyParameters(item, "identity-file")["preferences"].(string), "原图扎衣") {
		t.Fatal("upper dressing constraint leaked to full")
	}
}
