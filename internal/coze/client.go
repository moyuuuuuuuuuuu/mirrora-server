package coze

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
		return Result{}, fmt.Errorf("coze_http_%d", resp.StatusCode)
	}
	var envelope struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil || envelope.Code != 0 {
		return Result{}, fmt.Errorf("coze_api_error")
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
		return Result{}, fmt.Errorf("coze_output_mismatch")
	}
	if data.Image == "" {
		data.Image = data.Data
	}
	data.Analysis = strings.TrimSpace(data.Analysis)
	if data.Analysis == "" {
		return Result{}, fmt.Errorf("coze_output_mismatch")
	}
	return Result{Analysis: data.Analysis, Image: strings.TrimSpace(data.Image)}, nil
}
