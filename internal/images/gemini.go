package images

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"image/png"
)

const geminiImageModel = "gemini-nano-banana-3"

func (a imageArgs) aspectRatio() string {
	switch a.Shape {
	case "landscape":
		return "3:2"
	case "portrait":
		return "2:3"
	default:
		return "1:1"
	}
}

// Use Google's native generateContent wire format. Neither the tool nor the
// prompt can override the model, billing credential, resolution or destination.
func (a imageArgs) geminiBody() []byte {
	body, _ := json.Marshal(map[string]any{
		"contents": []any{map[string]any{
			"role": "user", "parts": []any{map[string]string{"text": a.Prompt}},
		}},
		"generationConfig": map[string]any{
			"candidateCount":     1,
			"responseModalities": []string{"IMAGE"},
			"imageConfig":        map[string]string{"aspectRatio": a.aspectRatio(), "imageSize": "1K"},
		},
	})
	return body
}

// Google can return opaque JPEG or transparent PNG. Consume only one final
// inline image, never a thought preview or a URL. Keep the existing MCP contract
// of a verified PNG on disk, with bounded decoding before any pixel allocation.
func geminiPNG(body []byte) []byte {
	type blob struct {
		MIMEType string
		Data     []byte
	}
	var result struct {
		Candidates []struct {
			FinishReason string
			Content      struct {
				Parts []struct {
					Thought    bool
					InlineData *blob
				}
			}
		}
	}
	if json.Unmarshal(body, &result) != nil || len(result.Candidates) != 1 {
		return nil
	}
	candidate := result.Candidates[0]
	if candidate.FinishReason != "" && candidate.FinishReason != "STOP" {
		return nil
	}
	var final *blob
	for _, part := range candidate.Content.Parts {
		if part.Thought || part.InlineData == nil {
			continue
		}
		if final != nil {
			return nil
		}
		final = part.InlineData
	}
	if final == nil {
		return nil
	}
	const maxSide = 2048
	switch final.MIMEType {
	case "image/png":
		cfg, err := png.DecodeConfig(bytes.NewReader(final.Data))
		if err != nil || cfg.Width > maxSide || cfg.Height > maxSide {
			return nil
		}
		r := bytes.NewReader(final.Data)
		if _, err := png.Decode(r); err != nil || r.Len() != 0 {
			return nil
		}
		return final.Data
	case "image/jpeg":
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(final.Data))
		if err != nil || cfg.Width > maxSide || cfg.Height > maxSide {
			return nil
		}
		img, err := jpeg.Decode(bytes.NewReader(final.Data))
		if err != nil {
			return nil
		}
		var pngData bytes.Buffer
		if png.Encode(&pngData, img) != nil {
			return nil
		}
		return pngData.Bytes()
	}
	return nil
}

func geminiImageHTTPError(code int) error {
	var hint string
	switch code {
	case 400, 422:
		hint = "请检查 Google 密钥、提示词和内容政策。"
	case 401, 403, 404:
		hint = "请检查 AI Studio 项目的密钥、结算状态和 Nano Banana 模型权限。"
	case 402, 429:
		hint = "请检查 AI Studio 项目的 API 额度、结算状态和速率限制。"
	default:
		hint = "请检查 Google 服务和网络。"
	}
	return fmt.Errorf("Google 生图未完成（HTTP %d）。%s", code, hint)
}
