package service

import (
	"context"
	"mirror/server/internal/coze"
	"mirror/server/internal/domain"
	"mirror/server/internal/storage"
)

const lowerPlateOcclusionHint = "图4上部的透明缺口是上一件上衣遮挡的未知区域，不代表新的裤装剪裁、弧形口袋或背带等细节。移除旧上衣后，将缺口补全为连续的同款裤料；保留实际可见裤腰、门襟按钮和裤腿位置，不留下旧上衣的轮廓。"

// Current trousers supply an in-place styling plate, not a person or anatomy.
// Identity and pose are independently read from the confirmed original.
func (s *Service) preservedLowerReference(ctx context.Context, item *domain.Consultation) (string, error) {
	if item.Studio.EditScope != "upper" || item.ParentConsultationID == "" {
		return "", nil
	}
	base, err := s.repo.GetPersonBase(ctx, item.UserID, item.Studio.BaseID)
	if err != nil {
		return "", err
	}
	url, err := s.garmentUnderlayerURL(ctx, item, base.DisplayURL)
	if err != nil {
		return "", err
	}
	if url == base.DisplayURL {
		return "", nil
	}
	source, err := storage.ReadPrivate(ctx, s.store, url)
	if err != nil {
		return "", invalidInput("asset_unavailable")
	}
	return s.uploadPreservedLowerReference(ctx, item, source)
}

func (s *Service) uploadPreservedLowerReference(ctx context.Context, item *domain.Consultation, source []byte) (string, error) {
	if s.FaceGuard == nil {
		return "", invalidInput("face_protection_unavailable")
	}
	material, err := s.FaceGuard.LowerGarmentPlate(ctx, source)
	if err != nil {
		return "", err
	}
	if err = s.diagnosticRecord(item, "input-lower-plate.png", material); err != nil {
		return "", err
	}
	file, err := s.coze.UploadImage(ctx, material)
	if err != nil {
		return "", err
	}
	if err = s.diagnosticRecord(item, "upload-lower-plate.txt", []byte(file.Diagnostic)); err != nil {
		return "", err
	}
	return coze.FileInput(file.ID), nil
}
