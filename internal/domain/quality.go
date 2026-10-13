package domain

import (
	"regexp"
	"strings"
)

var missingPhoto = regexp.MustCompile(`(?:未(?:接收|收|获取)到|没有收到)(?:您|你)?(?:上传)?(?:的)?(?:待分析)?(?:实拍)?(?:照片|图片)`)

// ResultFailure also classifies historical successes without changing stored records.
func ResultFailure(analysis, image string) string {
	if missingPhoto.MatchString(analysis) {
		return "coze_photo_not_analyzed"
	}
	if strings.TrimSpace(analysis) == "" {
		return "coze_output_mismatch"
	}
	if strings.TrimSpace(image) == "" {
		return "coze_image_missing"
	}
	return ""
}
