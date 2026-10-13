package service

import (
	"context"
	"mirror/server/internal/domain"
	"testing"
)

func TestPresentRejectsHistoricalInvalidSuccessWithoutMutatingRecord(t *testing.T) {
	original := &domain.Consultation{Status: domain.StatusSucceeded, Analysis: "当前未接收到您上传的待分析实拍照片", ResultImageURL: "https://example.com/image.png"}
	s := &Service{}
	got, err := s.present(context.Background(), original)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.StatusFailed || got.ErrorCode != "coze_photo_not_analyzed" {
		t.Fatalf("invalid result classification: %v", got.Status)
	}
	if original.Status != domain.StatusSucceeded || original.ErrorCode != "" {
		t.Fatal("presentation mutated stored record")
	}
}
