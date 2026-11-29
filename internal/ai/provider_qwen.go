package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"otzi-tattoo-api/internal/stencil"
)

type namedVisionBox struct {
	XMin float64 `json:"xmin"`
	YMin float64 `json:"ymin"`
	XMax float64 `json:"xmax"`
	YMax float64 `json:"ymax"`
}

func parseFlexBox(raw json.RawMessage) (stencil.NormalizedBox, bool) {
	t := strings.TrimSpace(string(raw))
	if t == "" || t == "null" {
		return stencil.NormalizedBox{}, false
	}
	if strings.HasPrefix(t, "[") {
		var arr []float64
		if json.Unmarshal([]byte(t), &arr) == nil {
			if nb, ok := toNormBox(arr); ok {
				return nb, true
			}
		}
		var nested []json.RawMessage
		if json.Unmarshal([]byte(t), &nested) == nil && len(nested) > 0 {
			return parseFlexBox(nested[0])
		}
		return stencil.NormalizedBox{}, false
	}
	var nb namedVisionBox
	if json.Unmarshal([]byte(t), &nb) == nil {
		if b, ok := toNormBox([]float64{nb.YMin, nb.XMin, nb.YMax, nb.XMax}); ok {
			return b, true
		}
	}
	return stencil.NormalizedBox{}, false
}

type qwenVisionPayload struct {
	TattooBox    json.RawMessage        `json:"tattoo_box"`
	BoundingBox  json.RawMessage        `json:"bounding_box"`
	BBox         json.RawMessage        `json:"bbox"`
	Box2D        json.RawMessage        `json:"box_2d"`
	XMin         *float64               `json:"xmin"`
	YMin         *float64               `json:"ymin"`
	XMax         *float64               `json:"xmax"`
	YMax         *float64               `json:"ymax"`
	TattooParts  []geminiVisionBoxEntry `json:"tattoo_parts"`
	ExcludeBoxes []geminiVisionBoxEntry `json:"exclude_boxes"`
}

func (c *Client) extractQwenVision(ctx context.Context, src image.Image, _ bool, task ExtractTask) (image.Image, string, error) {
	jpgBytes, err := encodeVisionJPEG(src, maxVisionSourceLong)
	if err != nil {
		return nil, "qwen_vision", err
	}
	dataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpgBytes)
	qwenPrompt := tattooBoxVisionPrompt
	if task == TaskRemoveBackground {
		qwenPrompt = removeBgBoxVisionPrompt
	}

	payload := map[string]any{
		"model":           c.cfg.DashScopeVisionModel,
		"temperature":     0.0,
		"enable_thinking": false,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{
						"type": "image_url",
						"image_url": map[string]string{
							"url": dataURI,
						},
					},
					map[string]any{
						"type": "text",
						"text": qwenPrompt,
					},
				},
			},
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "qwen_vision", fmt.Errorf("%w: falha ao serializar requisição Qwen Vision", ErrUpstreamFailed)
	}

	endpoint := c.cfg.DashScopeBaseURL + "/compatible-mode/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, "qwen_vision", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.DashScopeAPIKey)

	callStart := time.Now()
	log.Printf("[AI:qwen_vision] calling model=%s", c.cfg.DashScopeVisionModel)
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "qwen_vision", ctx.Err()
		}
		log.Printf("[AI:qwen_vision] model=%s -> network err (%dms): %v", c.cfg.DashScopeVisionModel, time.Since(callStart).Milliseconds(), err)
		return nil, "qwen_vision", fmt.Errorf("%w: erro de rede com Qwen Vision", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		return nil, "qwen_vision", fmt.Errorf("%w: erro ao ler resposta do Qwen Vision", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("qwen_vision", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:qwen_vision] model=%s -> HTTP %d (%dms) err=%v", c.cfg.DashScopeVisionModel, resp.StatusCode, elapsedMs, err)
		return nil, "qwen_vision", err
	}
	log.Printf("[AI:qwen_vision] model=%s -> HTTP %d (%dms)", c.cfg.DashScopeVisionModel, resp.StatusCode, elapsedMs)
	c.recordOpenAIStyleUsage("qwen_vision", c.cfg.DashScopeVisionModel, respBytes)

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
		return nil, "qwen_vision", fmt.Errorf("%w: resposta JSON inválida do Qwen Vision", ErrUpstreamFailed)
	}

	clean := stripJSONFences(parsed.Choices[0].Message.Content)
	if start, end := strings.IndexByte(clean, '{'), strings.LastIndexByte(clean, '}'); start >= 0 && end > start {
		clean = clean[start : end+1]
	}
	var qv qwenVisionPayload
	if err := json.Unmarshal([]byte(clean), &qv); err != nil {
		return nil, "qwen_vision", fmt.Errorf("%w: JSON semântico inválido do Qwen Vision", ErrInvalidAIImage)
	}

	guidance := &stencil.SemanticGuidance{}
	var foundBox bool
	for _, candidate := range []json.RawMessage{qv.TattooBox, qv.BoundingBox, qv.BBox, qv.Box2D} {
		if tb, ok := parseFlexBox(candidate); ok {
			guidance.TattooBox = &tb
			foundBox = true
			break
		}
	}
	if !foundBox && qv.XMin != nil && qv.YMin != nil && qv.XMax != nil && qv.YMax != nil {
		if tb, ok := toNormBox([]float64{*qv.YMin, *qv.XMin, *qv.YMax, *qv.XMax}); ok {
			guidance.TattooBox = &tb
			foundBox = true
		}
	}
	if !foundBox {
		return nil, "qwen_vision", fmt.Errorf("%w: caixa da tatuagem ausente no Qwen Vision", ErrInvalidAIImage)
	}
	for _, p := range qv.TattooParts {
		if nb, ok := toNormBox(p.Box2D); ok {
			guidance.TattooParts = append(guidance.TattooParts, nb)
		}
	}
	for _, eb := range qv.ExcludeBoxes {
		if nb, ok := toNormBox(eb.Box2D); ok {
			guidance.ExcludeBoxes = append(guidance.ExcludeBoxes, nb)
		}
	}

	var isolated *image.NRGBA
	if task == TaskRemoveBackground {
		isolated = stencil.RemoveBackgroundWithGuidance(src, guidance)
	} else {
		isolated = stencil.IsolateTattooWithGuidance(src, guidance)
	}
	if isolated == nil {
		return nil, "qwen_vision", ErrInvalidAIImage
	}
	ib := isolated.Bounds()
	log.Printf("[AI:qwen_vision] task=%s isolated bounds=%dx%d", task, ib.Dx(), ib.Dy())
	return isolated, "qwen_vision", nil
}
