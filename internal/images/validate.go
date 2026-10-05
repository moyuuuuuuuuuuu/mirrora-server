package images

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"

	_ "golang.org/x/image/webp"
)

// Bound decompression work as well as encoded bytes. Signatures alone are not
// sufficient: truncated files must never be accepted as a completed result.
func Validate(data []byte) (string, string, error) {
	ct := http.DetectContentType(data)
	ext := map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}[ct]
	if ext == "" {
		return "", "", fmt.Errorf("unsupported_photo_type")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 || int64(config.Width)*int64(config.Height) > 20_000_000 {
		return "", "", fmt.Errorf("invalid_photo_dimensions")
	}
	img, decoded, err := image.Decode(bytes.NewReader(data))
	if err != nil || decoded != format || img.Bounds().Dx() != config.Width || img.Bounds().Dy() != config.Height {
		return "", "", fmt.Errorf("invalid_photo")
	}
	return ct, ext, nil
}
