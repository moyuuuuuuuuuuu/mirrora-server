package coze

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	Token string
	HTTP  *http.Client
}
type Result struct {
	Analysis string
	Image    string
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

func (c Client) Run(ctx context.Context, workflowID string, params map[string]any) (Result, error) {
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
	if err != nil {
		return Result{}, err
	}
	if resp.StatusCode/100 != 2 {
		return Result{}, &RunError{Code: fmt.Sprintf("coze_http_%d", resp.StatusCode), Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	var envelope struct {
		Code   int             `json:"code"`
		Msg    string          `json:"msg"`
		Data   json.RawMessage `json:"data"`
		Detail struct {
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
		Analysis string `json:"analysis"`
		Image    string `json:"image"`
		Data     string `json:"data"`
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
	data.Analysis = strings.TrimSpace(data.Analysis)
	if data.Analysis == "" {
		return Result{}, &RunError{Code: "coze_output_mismatch", Detail: responseDetail(resp.StatusCode, resp.Header.Get("Content-Type"), raw)}
	}
	return Result{Analysis: data.Analysis, Image: strings.TrimSpace(data.Image)}, nil
}
