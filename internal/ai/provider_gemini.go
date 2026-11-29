package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"otzi-tattoo-api/internal/stencil"
)

type geminiBlob struct {
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

func (c *Client) extractGemini(ctx context.Context, pngBytes []byte, opts ExtractOptions) (image.Image, string, error) {
	var models []string
	if opts.HD && c.cfg.GeminiProModel != "" {
		models = append(models, c.cfg.GeminiProModel)
	}
	if c.cfg.GeminiModel != "" && (len(models) == 0 || models[0] != c.cfg.GeminiModel) {
		models = append(models, c.cfg.GeminiModel)
	}

	payload := map[string]any{
		"contents": []any{
			map[string]any{
				"parts": []any{
					map[string]any{
						"inlineData": map[string]any{
							"mimeType": "image/png",
							"data":     base64.StdEncoding.EncodeToString(pngBytes),
						},
					},
					map[string]any{
						"text": promptForOptions(opts),
					},
				},
			},
		},
		"generationConfig": map[string]any{
			"responseModalities": []string{"IMAGE"},
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "gemini", fmt.Errorf("%w: falha ao serializar requisição Gemini", ErrUpstreamFailed)
	}

	var lastErr error
	for idx, modelName := range models {
		img, callErr := c.callGeminiImageModel(ctx, modelName, rawBody, opts)
		if callErr == nil {
			return img, "gemini", nil
		}
		lastErr = callErr
		if idx+1 < len(models) && !errors.Is(callErr, ErrUpstreamAuth) && ctx.Err() == nil {
			log.Printf("[AI:gemini] model=%s failed (%v), cascading to next model=%s", modelName, callErr, models[idx+1])
			continue
		}
		return nil, "gemini", callErr
	}
	return nil, "gemini", lastErr
}

func (c *Client) callGeminiImageModel(ctx context.Context, modelName string, rawBody []byte, opts ExtractOptions) (image.Image, error) {
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", c.cfg.GeminiBaseURL, url.PathEscape(modelName))
	log.Printf("[AI:gemini] calling model=%s task=%s hd=%v payload_bytes=%d", modelName, opts.Task, opts.HD, len(rawBody))
	callStart := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.cfg.GeminiAPIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("[AI:gemini] model=%s -> network err (%dms): %v", modelName, time.Since(callStart).Milliseconds(), err)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: erro de rede com Gemini", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		log.Printf("[AI:gemini] model=%s -> HTTP %d read err (%dms): %v", modelName, resp.StatusCode, elapsedMs, err)
		return nil, fmt.Errorf("%w: erro ao ler resposta do Gemini", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("gemini", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:gemini] model=%s -> HTTP %d (%dms) err=%v", modelName, resp.StatusCode, elapsedMs, err)
		return nil, err
	}
	c.recordGeminiUsage("gemini", modelName, respBytes)

	var parsed struct {
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text            string      `json:"text"`
					InlineData      *geminiBlob `json:"inlineData"`
					InlineDataSnake *geminiBlob `json:"inline_data"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("%w: resposta JSON inválida do Gemini", ErrUpstreamFailed)
	}

	var finishReason string
	for _, cand := range parsed.Candidates {
		if finishReason == "" {
			finishReason = cand.FinishReason
		}
		for _, part := range cand.Content.Parts {
			blob := part.InlineData
			if blob == nil {
				blob = part.InlineDataSnake
			}
			if blob != nil && strings.TrimSpace(blob.Data) != "" {
				img, err := decodeAndCapBase64Image(blob.Data)
				if err != nil {
					return nil, err
				}
				ib := img.Bounds()
				log.Printf("[AI:gemini] ok model=%s dims=%dx%d (%dms)", modelName, ib.Dx(), ib.Dy(), elapsedMs)
				return img, nil
			}
		}
	}

	log.Printf("[AI:gemini] model=%s -> HTTP %d (%dms) no image in response finishReason=%q blockReason=%q",
		modelName, resp.StatusCode, elapsedMs, finishReason, parsed.PromptFeedback.BlockReason)
	return nil, ErrInvalidAIImage
}

type geminiVisionBoxEntry struct {
	Label string    `json:"label"`
	Box2D []float64 `json:"box_2d"`
}

type geminiVisionPayload struct {
	TattooBox     []float64         `json:"tattoo_box"`
	TattooParts   []json.RawMessage `json:"tattoo_parts"`
	ExcludeBoxes  []json.RawMessage `json:"exclude_boxes"`
	TattooPolygon [][]float64       `json:"tattoo_polygon"`
}

func parseVisionBoxEntry(raw json.RawMessage) (stencil.NormalizedBox, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return stencil.NormalizedBox{}, false
	}
	if strings.HasPrefix(trimmed, "[") {
		var coords []float64
		if json.Unmarshal(raw, &coords) == nil {
			return toNormBox(coords)
		}
		return stencil.NormalizedBox{}, false
	}
	var entry geminiVisionBoxEntry
	if json.Unmarshal(raw, &entry) == nil {
		return toNormBox(entry.Box2D)
	}
	return stencil.NormalizedBox{}, false
}

func (c *Client) extractGeminiVision(ctx context.Context, src image.Image, hd bool, task ExtractTask) (image.Image, string, error) {
	jpgBytes, err := encodeVisionJPEG(src, maxVisionSourceLong)
	if err != nil {
		return nil, "gemini_vision", err
	}

	boxArraySchema := map[string]any{
		"type":  "ARRAY",
		"items": map[string]any{"type": "INTEGER"},
	}

	responseSchema := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"tattoo_box": boxArraySchema,
			"tattoo_parts": map[string]any{
				"type":  "ARRAY",
				"items": boxArraySchema,
			},
			"exclude_boxes": map[string]any{
				"type":  "ARRAY",
				"items": boxArraySchema,
			},
			"tattoo_polygon": map[string]any{
				"type": "ARRAY",
				"items": map[string]any{
					"type":  "ARRAY",
					"items": map[string]any{"type": "INTEGER"},
				},
			},
		},
		"required": []string{"tattoo_box", "tattoo_parts", "exclude_boxes", "tattoo_polygon"},
	}

	visionPrompt := tattooSemanticVisionPrompt
	if task == TaskRemoveBackground {
		visionPrompt = removeBgSemanticVisionPrompt
		if hd {
			visionPrompt = removeBgSemanticVisionPromptHD
		}
	} else if hd {
		visionPrompt = tattooSemanticVisionPromptHD
	}

	payload := map[string]any{
		"contents": []any{
			map[string]any{
				"parts": []any{
					map[string]any{
						"inlineData": map[string]any{
							"mimeType": "image/jpeg",
							"data":     base64.StdEncoding.EncodeToString(jpgBytes),
						},
					},
					map[string]any{
						"text": visionPrompt,
					},
				},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      0.0,
			"maxOutputTokens":  1024,
			"responseMimeType": "application/json",
			"responseSchema":   responseSchema,
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "gemini_vision", fmt.Errorf("%w: falha ao serializar requisição Gemini Vision", ErrUpstreamFailed)
	}

	var candidateModels []string
	if hd && c.cfg.GeminiProVisionModel != "" {
		candidateModels = append(candidateModels, c.cfg.GeminiProVisionModel)
	}
	appendUnique := func(m string) {
		if m == "" {
			return
		}
		for _, existing := range candidateModels {
			if existing == m {
				return
			}
		}
		candidateModels = append(candidateModels, m)
	}
	appendUnique(c.cfg.GeminiVisionModel)
	for _, alt := range []string{"gemini-3.5-flash-lite", "gemini-flash-lite-latest"} {
		appendUnique(alt)
	}

	var respBytes []byte
	var usedModel string
	var lastStatusErr error
	for _, modelName := range candidateModels {
		callStart := time.Now()
		log.Printf("[AI:gemini_vision] calling model=%s", modelName)
		endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", c.cfg.GeminiBaseURL, url.PathEscape(modelName))
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
		if reqErr != nil {
			return nil, "gemini_vision", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-goog-api-key", c.cfg.GeminiAPIKey)

		resp, doErr := c.client.Do(req)
		if doErr != nil {
			if ctx.Err() != nil {
				return nil, "gemini_vision", ctx.Err()
			}
			log.Printf("[AI:gemini_vision] model=%s -> network err (%dms): %v", modelName, time.Since(callStart).Milliseconds(), doErr)
			return nil, "gemini_vision", fmt.Errorf("%w: erro de rede com Gemini Vision", ErrUpstreamFailed)
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
		resp.Body.Close()
		elapsedMs := time.Since(callStart).Milliseconds()
		if readErr != nil {
			return nil, "gemini_vision", fmt.Errorf("%w: erro ao ler resposta do Gemini Vision", ErrUpstreamFailed)
		}

		if resp.StatusCode == http.StatusOK {
			log.Printf("[AI:gemini_vision] model=%s -> HTTP 200 (%dms)", modelName, elapsedMs)
			respBytes = body
			usedModel = modelName
			lastStatusErr = nil
			break
		}

		lastStatusErr = mapUpstreamHTTPStatus("gemini_vision", resp.StatusCode, body)
		// If high demand (503) or not found (404), try the next candidate model in the cascade
		if resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusNotFound {
			log.Printf("[AI:gemini_vision] model=%s -> HTTP %d (%dms), trying next model...", modelName, resp.StatusCode, elapsedMs)
			continue
		}
		log.Printf("[AI:gemini_vision] model=%s -> HTTP %d (%dms) err=%v", modelName, resp.StatusCode, elapsedMs, lastStatusErr)
		// If auth error or rate limited, stop and propagate
		return nil, "gemini_vision", lastStatusErr
	}

	if lastStatusErr != nil {
		return nil, "gemini_vision", lastStatusErr
	}
	c.recordGeminiUsage("gemini_vision", usedModel, respBytes)

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, "gemini_vision", fmt.Errorf("%w: resposta JSON inválida do Gemini Vision", ErrUpstreamFailed)
	}

	var sb strings.Builder
	for _, cand := range parsed.Candidates {
		for _, part := range cand.Content.Parts {
			sb.WriteString(part.Text)
		}
		if sb.Len() > 0 {
			break
		}
	}

	vision, err := parseGeminiVisionPayload(sb.String())
	if err != nil {
		return nil, "gemini_vision", fmt.Errorf("%w: JSON semântico inválido do Gemini Vision", ErrInvalidAIImage)
	}

	guidance := &stencil.SemanticGuidance{}
	if tb, ok := toNormBox(vision.TattooBox); ok {
		guidance.TattooBox = &tb
	}
	for _, p := range vision.TattooParts {
		if nb, ok := parseVisionBoxEntry(p); ok {
			guidance.TattooParts = append(guidance.TattooParts, nb)
		}
	}
	for _, eb := range vision.ExcludeBoxes {
		if nb, ok := parseVisionBoxEntry(eb); ok {
			guidance.ExcludeBoxes = append(guidance.ExcludeBoxes, nb)
		}
	}
	guidance.TattooPolygon = toNormPolygon(vision.TattooPolygon)
	log.Printf("[AI:gemini_vision] task=%s semantic boxes: tattoo_box=%v parts=%d excludes=%d poly_pts=%d",
		task, vision.TattooBox, len(guidance.TattooParts), len(guidance.ExcludeBoxes), len(guidance.TattooPolygon))

	var isolated *image.NRGBA
	if task == TaskRemoveBackground {
		isolated = stencil.RemoveBackgroundWithGuidance(src, guidance)
	} else {
		isolated = stencil.IsolateTattooWithGuidance(src, guidance)
	}
	if isolated == nil {
		return nil, "gemini_vision", ErrInvalidAIImage
	}
	ib := isolated.Bounds()
	log.Printf("[AI:gemini_vision] task=%s isolated bounds=%dx%d", task, ib.Dx(), ib.Dy())
	return isolated, "gemini_vision", nil
}

func parseGeminiVisionPayload(raw string) (geminiVisionPayload, error) {
	var out geminiVisionPayload
	clean := stripJSONFences(raw)
	if clean == "" {
		return out, errors.New("empty response")
	}
	if err := json.Unmarshal([]byte(clean), &out); err == nil {
		return out, nil
	}
	if strings.HasPrefix(clean, "[") {
		var list []geminiVisionPayload
		if err := json.Unmarshal([]byte(clean), &list); err == nil && len(list) > 0 {
			return list[0], nil
		}
	}
	start := strings.IndexByte(clean, '{')
	end := strings.LastIndexByte(clean, '}')
	if start >= 0 && end > start {
		if err := json.Unmarshal([]byte(clean[start:end+1]), &out); err == nil {
			return out, nil
		}
	}
	return out, errors.New("invalid semantic vision JSON")
}
