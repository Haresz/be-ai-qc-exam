package ai

import (
	"encoding/base64"
	"fmt"
	"net/http"

	"github.com/ai-qc-exam/backend/internal/domain"
)

const (
	maxInlineImageBytes = 15 << 20
	maxInlineRequest    = 20 << 20
)

type preparedImage struct {
	base64   string
	mimeType string
}

func prepareImages(images [][]byte) ([]preparedImage, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("%w: no images provided", domain.ErrUnreadableImage)
	}

	prepared := make([]preparedImage, 0, len(images))
	total := 0
	for i, raw := range images {
		if len(raw) == 0 {
			return nil, wrapImageError(i, fmt.Errorf("%w: empty image", domain.ErrUnreadableImage))
		}
		total += len(raw)
		if total > maxInlineImageBytes {
			return nil, wrapImageError(i, fmt.Errorf("%w: images exceed the inline size limit", domain.ErrPayloadTooLarge))
		}
		mimeType := supportedImageMIME(raw)
		if mimeType == "" {
			return nil, wrapImageError(i, fmt.Errorf("%w: unsupported image type", domain.ErrUnreadableImage))
		}
		prepared = append(prepared, preparedImage{
			base64:   base64.StdEncoding.EncodeToString(raw),
			mimeType: mimeType,
		})
	}
	return prepared, nil
}

func supportedImageMIME(raw []byte) string {
	switch mimeType := http.DetectContentType(raw); mimeType {
	case "image/jpeg", "image/png", "image/webp":
		return mimeType
	default:
		return ""
	}
}

func encodedImageBytes(images []preparedImage) int {
	total := 0
	for _, image := range images {
		total += len(image.base64)
	}
	return total
}
