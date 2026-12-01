package coze

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"time"

	"mirror/server/internal/images"
)

type UploadedFile struct{ ID, Diagnostic string }

var fileID = regexp.MustCompile(`^[0-9]{1,64}$`)

// UploadImage stages a private reference inside the same Coze account. IDs are
// request inputs, never permanent storage URLs. No retries or URL fallback.
func (c Client) UploadImage(ctx context.Context, data []byte) (UploadedFile, error) {
	if c.Token == "" {
		return UploadedFile{}, fmt.Errorf("workflow_not_configured")
	}
	if len(data) == 0 || int64(len(data)) > MaxResourceBytes {
		return UploadedFile{}, fmt.Errorf("coze_resource_too_large")
	}
	_, ext, err := images.Validate(data)
	if err != nil {
		return UploadedFile{}, err
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "reference."+ext)
	if err != nil {
		return UploadedFile{}, err
	}
	if _, err = part.Write(data); err != nil {
		return UploadedFile{}, err
	}
	if err = writer.Close(); err != nil {
		return UploadedFile{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.coze.cn/v1/files/upload", &body)
	if err != nil {
		return UploadedFile{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	h := c.HTTP
	if h == nil {
		h = &http.Client{Timeout: time.Minute}
	}
	resp, err := h.Do(req)
	if err != nil {
		return UploadedFile{}, &RunError{Code: "coze_file_upload_failed", Detail: "file upload transport failed"}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil {
		return UploadedFile{}, &RunError{Code: "coze_file_upload_failed", Detail: "file upload response interrupted"}
	}
	detail := responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			ID    string `json:"id"`
			Bytes int    `json:"bytes"`
		} `json:"data"`
	}
	if resp.StatusCode/100 != 2 || len(raw) > 2<<20 || json.Unmarshal(raw, &envelope) != nil || envelope.Code != 0 || !fileID.MatchString(envelope.Data.ID) || envelope.Data.Bytes != len(data) {
		return UploadedFile{}, &RunError{Code: "coze_file_upload_failed", Detail: detail}
	}
	return UploadedFile{ID: envelope.Data.ID, Diagnostic: detail}, nil
}

func FileInput(id string) string {
	b, _ := json.Marshal(map[string]string{"file_id": id})
	return string(b)
}
