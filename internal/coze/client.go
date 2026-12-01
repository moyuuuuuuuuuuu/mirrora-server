package coze

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	Token string
	HTTP  *http.Client
}

// Coze limits each input file independently, including every try-on reference.
const MaxResourceBytes int64 = 5 << 20

var missingPhoto = regexp.MustCompile(`(?:未(?:接收|收|获取)到|没有收到)(?:您|你)?(?:上传)?(?:的)?(?:待分析)?(?:实拍)?(?:照片|图片)`)
var generationFailure = regexp.MustCompile(`(?i)\b(?:error|failed|failure)\b|失败|错误`)

type Result struct {
	Analysis  string
	Image     string
	ExecuteID string
	DebugURL  string
	// Kept only by the explicit local diagnostic allowlist, never an API field.
	RawResponse string `json:"-"`
}

type RunError struct {
	Code   string
	Detail string
}

func (e *RunError) Error() string { return e.Code }

func responseDetail(status int, contentType string, raw []byte) string {
	const maxBody = 16 << 10
	truncated := len(raw) > maxBody
	if truncated {
		raw = raw[:maxBody]
	}
	body := strings.ToValidUTF8(string(raw), "�")
	if truncated {
		body += "\n...[truncated]"
	}
	return fmt.Sprintf("status=%d\ncontent_type=%s\nbody=%s", status, contentType, body)
}

func (c Client) Run(ctx context.Context, workflowID string, params map[string]any) (result Result, runErr error) {
	if c.Token == "" || workflowID == "" {
		return Result{}, fmt.Errorf("workflow_not_configured")
	}
	body, _ := json.Marshal(map[string]any{"workflow_id": workflowID, "parameters": params, "is_async": false})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.coze.cn/v1/workflow/run", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	h := c.HTTP
	if h == nil {
		h = &http.Client{Timeout: 9 * time.Minute}
	}
	resp, err := h.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	// Retain the actual response on both successful and failed runs. Provider
	// code/msg/log_id would otherwise disappear when extracting the image URL.
	defer func() { result.RawResponse = string(raw) }()
	if err != nil {
		return Result{}, err
	}
	if resp.StatusCode/100 != 2 {
		return Result{}, &RunError{Code: fmt.Sprintf("coze_http_%d", resp.StatusCode), Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	var envelope struct {
		ExecuteID string          `json:"execute_id"`
		DebugURL  string          `json:"debug_url"`
		Code      int             `json:"code"`
		Msg       string          `json:"msg"`
		Data      json.RawMessage `json:"data"`
		Detail    struct {
			LogID string `json:"logid"`
		} `json:"detail"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil {
		return Result{}, &RunError{Code: "coze_api_error", Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	if envelope.Code != 0 {
		log.Printf("coze workflow failed: code=%d msg=%q logid=%s", envelope.Code, envelope.Msg, envelope.Detail.LogID)
		return Result{}, &RunError{Code: fmt.Sprintf("coze_api_%d", envelope.Code), Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	var data struct {
		Analysis          string `json:"analysis"`
		Image             string `json:"image"`
		Data              string `json:"data"`
		GenerationMessage string `json:"generation_message"`
	}
	if err = json.Unmarshal(envelope.Data, &data); err != nil {
		var encoded string
		if json.Unmarshal(envelope.Data, &encoded) == nil {
			err = json.Unmarshal([]byte(encoded), &data)
		}
	}
	if err != nil {
		return Result{}, &RunError{Code: "coze_output_mismatch", Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	if data.Image == "" {
		data.Image = data.Data
	}
	// A workflow can report code=0 while the image node returns data=null and
	// msg="Biz error". Keep the provider response for diagnosis and never let
	// an independent static analysis or image branch disguise that failure.
	if generationFailure.MatchString(data.GenerationMessage) {
		return Result{}, &RunError{Code: "coze_generation_failed", Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	data.Analysis = strings.TrimSpace(data.Analysis)
	if data.Analysis == "" {
		return Result{}, &RunError{Code: "coze_output_mismatch", Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	image := strings.TrimSpace(data.Image)
	if image == "" {
		return Result{}, &RunError{Code: "coze_image_missing", Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	u, err := url.Parse(image)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return Result{}, &RunError{Code: "coze_image_invalid", Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	// Explicit missing-photo replies are not personalized analysis, even if an
	// independent image-generation branch succeeds. Avoid rejecting uncertainty
	// about lighting or individual features in otherwise valid advice.
	if missingPhoto.MatchString(data.Analysis) {
		return Result{}, &RunError{Code: "coze_photo_not_analyzed", Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	return Result{Analysis: data.Analysis, Image: image, ExecuteID: envelope.ExecuteID, DebugURL: envelope.DebugURL}, nil
}
