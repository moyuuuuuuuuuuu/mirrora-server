package coze

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRunValidatesWorkflowOutput(t *testing.T) {
	for _, tc := range []struct {
		name, analysis, image, wantError string
		encoded                          bool
	}{
		{"valid", "具体建议", "https://s.coze.cn/t/test/", "", false},
		{"encoded", "具体建议", "https://images.test/result.png", "", true},
		{"skin missing image", "皮肤建议", "", "coze_image_missing", true},
		{"whitespace image", "皮肤建议", "  ", "coze_image_missing", false},
		{"non URL image", "建议", "not-an-image", "coze_image_invalid", false},
		{"insecure image", "建议", "http://images.test/result.png", "coze_image_invalid", false},
		{"credentials in URL", "建议", "https://user:password@images.test/result.png", "coze_image_invalid", false},
		{"hair missing photo", "当前未接收到您上传照片的可见人物特征数据，无法提供方案", "https://images.test/result.png", "coze_photo_not_analyzed", true},
		{"real hair photo lost in analysis branch", "当前未接收到您上传的待分析实拍照片，无法观察脸部轮廓比例、发际线、头型、发量发质、当前发型等核心可见特征", "https://images.test/result.png", "coze_photo_not_analyzed", true},
		{"real hair retry missing features", "当前未获取到您上传照片中的人物可见特征信息，无法针对性制定适配的发型方案", "https://images.test/result.png", "coze_photo_not_analyzed", true},
		{"lighting uncertainty is valid", "照片光线影响判断，发际线部分不可见。建议自然侧分。", "https://images.test/result.png", "", false},
		{"missing analysis", "  ", "https://images.test/result.png", "coze_output_mismatch", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := any(map[string]string{"analysis": tc.analysis, "image": tc.image})
			if tc.encoded {
				b, _ := json.Marshal(data)
				data = string(b)
			}
			raw, _ := json.Marshal(map[string]any{"code": 0, "data": data, "execute_id": "execution-test", "debug_url": "https://www.coze.cn/work_flow?execute_id=test"})
			client := Client{Token: "test-token", HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				var payload struct {
					WorkflowID string         `json:"workflow_id"`
					Parameters map[string]any `json:"parameters"`
				}
				if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if payload.WorkflowID != "hair-workflow" || payload.Parameters["include_beauty"] != false {
					t.Fatal("wrong workflow or parameter types")
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
			})}}
			result, err := client.Run(context.Background(), "hair-workflow", map[string]any{"include_beauty": false})
			if result.RawResponse != string(raw) {
				t.Fatal("original provider response lost")
			}
			serialized, marshalErr := json.Marshal(result)
			if marshalErr != nil || bytes.Contains(serialized, []byte("RawResponse")) {
				t.Fatal("private provider response exposed in serialized result", marshalErr)
			}
			if tc.wantError != "" {
				if err == nil || err.Error() != tc.wantError {
					t.Fatalf("want %s, got %v", tc.wantError, err)
				}
				if e, ok := err.(*RunError); !ok || !strings.Contains(e.Detail, "execution-test") {
					t.Fatal("missing diagnostic evidence")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result.Image != tc.image || result.Analysis != tc.analysis || result.ExecuteID != "execution-test" || result.DebugURL == "" {
				t.Fatal("lost output or execution trace")
			}
		})
	}
}

func TestRunSupportsLegacyDataImage(t *testing.T) {
	client := Client{Token: "test", HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"analysis":"建议","data":"https://images.test/legacy.png"}}`))}, nil
	})}}
	r, err := client.Run(context.Background(), "workflow", nil)
	if err != nil || r.Image != "https://images.test/legacy.png" {
		t.Fatalf("legacy output failed: %v", err)
	}
}

func TestRunPreservesImageNodeFailures(t *testing.T) {
	for _, tc := range []struct {
		name, message, image, want string
		encoded                    bool
	}{
		{"business failure", "Biz error", "", "coze_generation_failed", false},
		{"encoded business failure", "Biz error", "", "coze_generation_failed", true},
		{"contradictory image", "generation failed", "https://images.test/result.png", "coze_generation_failed", false},
		{"success without image", "success", "", "coze_image_missing", false},
		{"success", "success", "https://images.test/result.png", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := any(map[string]string{"analysis": "试衣效果仅供视觉参考", "image": tc.image, "generation_message": tc.message})
			if tc.encoded {
				b, _ := json.Marshal(data)
				data = string(b)
			}
			raw, _ := json.Marshal(map[string]any{"code": 0, "data": data, "execute_id": "node-failure-trace"})
			client := Client{Token: "test", HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil
			})}}
			_, err := client.Run(context.Background(), "workflow", nil)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			e, ok := err.(*RunError)
			if !ok || e.Code != tc.want || !strings.Contains(e.Detail, "node-failure-trace") || !strings.Contains(e.Detail, tc.message) {
				t.Fatalf("lost node failure or raw evidence: %v", err)
			}
		})
	}
}
