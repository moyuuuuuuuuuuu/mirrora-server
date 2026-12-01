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
