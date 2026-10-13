package domain

import "testing"

func TestResultFailure(t *testing.T) {
	for _, tt := range []struct{ analysis, image, code string }{
		{"当前未接收到您上传的待分析实拍照片，以下为通用建议", "https://example.com/image.png", "coze_photo_not_analyzed"},
		{"当前未获取到您上传照片中的人物可见特征信息", "https://example.com/image.png", "coze_photo_not_analyzed"},
		{"光线可能影响判断，建议保留长度", "https://example.com/image.png", ""},
		{"建议保留长度", "", "coze_image_missing"},
		{" ", "https://example.com/image.png", "coze_output_mismatch"},
	} {
		if got := ResultFailure(tt.analysis, tt.image); got != tt.code {
			t.Errorf("ResultFailure = %q, want %q", got, tt.code)
		}
	}
}
