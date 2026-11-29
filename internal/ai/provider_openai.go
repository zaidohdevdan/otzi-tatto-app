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
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
)

func (c *Client) extractOpenAI(ctx context.Context, pngBytes []byte, opts ExtractOptions) (image.Image, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	fields := map[string]string{
		"model":          c.cfg.OpenAIModel,
		"prompt":         promptForOptions(opts),
		"input_fidelity": "high",
		"size":           "auto",
		"background":     "opaque",
	}
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			return nil, "openai", fmt.Errorf("%w: falha ao montar formulário", ErrUpstreamFailed)
		}
	}

	// OpenAI requires an explicit image MIME Content-Type on the file part.
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", `form-data; name="image"; filename="tattoo.png"`)
	partHeader.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return nil, "openai", fmt.Errorf("%w: falha ao anexar imagem", ErrUpstreamFailed)
	}
	if _, err := part.Write(pngBytes); err != nil {
		return nil, "openai", fmt.Errorf("%w: falha ao gravar imagem", ErrUpstreamFailed)
	}
	if err := writer.Close(); err != nil {
		return nil, "openai", fmt.Errorf("%w: falha ao finalizar requisição", ErrUpstreamFailed)
	}

	endpoint := c.cfg.OpenAIBaseURL + "/v1/images/edits"
	log.Printf("[AI:openai] calling model=%s task=%s hd=%v payload_bytes=%d", c.cfg.OpenAIModel, opts.Task, opts.HD, body.Len())
	callStart := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, "openai", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.cfg.OpenAIAPIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("[AI:openai] model=%s -> network err (%dms): %v", c.cfg.OpenAIModel, time.Since(callStart).Milliseconds(), err)
		if ctx.Err() != nil {
			return nil, "openai", ctx.Err()
		}
		return nil, "openai", fmt.Errorf("%w: erro de rede com OpenAI", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		log.Printf("[AI:openai] model=%s -> HTTP %d read err (%dms): %v", c.cfg.OpenAIModel, resp.StatusCode, elapsedMs, err)
		return nil, "openai", fmt.Errorf("%w: erro ao ler resposta da OpenAI", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("openai", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:openai] model=%s -> HTTP %d (%dms) err=%v", c.cfg.OpenAIModel, resp.StatusCode, elapsedMs, err)
		return nil, "openai", err
	}
	c.recordOpenAIStyleUsage("openai", c.cfg.OpenAIModel, respBytes)

	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, "openai", fmt.Errorf("%w: resposta JSON inválida da OpenAI", ErrUpstreamFailed)
	}
	if len(parsed.Data) == 0 || strings.TrimSpace(parsed.Data[0].B64JSON) == "" {
		log.Printf("[AI:openai] model=%s -> HTTP %d (%dms) no image in response", c.cfg.OpenAIModel, resp.StatusCode, elapsedMs)
		return nil, "openai", ErrInvalidAIImage
	}

	img, err := decodeAndCapBase64Image(parsed.Data[0].B64JSON)
	if err != nil {
		return nil, "openai", err
	}
	ib := img.Bounds()
	log.Printf("[AI:openai] ok model=%s dims=%dx%d (%dms)", c.cfg.OpenAIModel, ib.Dx(), ib.Dy(), elapsedMs)
	return img, "openai", nil
}

func (c *Client) extractOpenRouter(ctx context.Context, pngBytes []byte, opts ExtractOptions) (image.Image, string, error) {
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	payload := map[string]any{
		"model":      c.cfg.OpenRouterModel,
		"modalities": []string{"image", "text"},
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
						"text": promptForOptions(opts),
					},
				},
			},
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "openrouter", fmt.Errorf("%w: falha ao serializar requisição OpenRouter", ErrUpstreamFailed)
	}

	endpoint := c.cfg.OpenRouterBaseURL + "/chat/completions"
	log.Printf("[AI:openrouter] calling model=%s task=%s hd=%v payload_bytes=%d", c.cfg.OpenRouterModel, opts.Task, opts.HD, len(rawBody))
	callStart := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, "openrouter", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.OpenRouterAPIKey)
	req.Header.Set("X-Title", "Otzi Tattoo")

	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("[AI:openrouter] model=%s -> network err (%dms): %v", c.cfg.OpenRouterModel, time.Since(callStart).Milliseconds(), err)
		if ctx.Err() != nil {
			return nil, "openrouter", ctx.Err()
		}
		return nil, "openrouter", fmt.Errorf("%w: erro de rede com OpenRouter", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		log.Printf("[AI:openrouter] model=%s -> HTTP %d read err (%dms): %v", c.cfg.OpenRouterModel, resp.StatusCode, elapsedMs, err)
		return nil, "openrouter", fmt.Errorf("%w: erro ao ler resposta OpenRouter", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("openrouter", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:openrouter] model=%s -> HTTP %d (%dms) err=%v", c.cfg.OpenRouterModel, resp.StatusCode, elapsedMs, err)
		return nil, "openrouter", err
	}
	c.recordOpenAIStyleUsage("openrouter", c.cfg.OpenRouterModel, respBytes)

	var parsed struct {
		Choices []struct {
			Message struct {
				Images []struct {
					ImageURL *struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"images"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, "openrouter", fmt.Errorf("%w: resposta JSON inválida do OpenRouter", ErrUpstreamFailed)
	}

	for _, ch := range parsed.Choices {
		for _, imgBlock := range ch.Message.Images {
			if imgBlock.ImageURL == nil {
				continue
			}
			// SSRF guard: only decode inline data:image/...;base64 payloads, never fetch remote URLs.
			if b64, ok := extractDataURIBase64(imgBlock.ImageURL.URL); ok {
				img, err := decodeAndCapBase64Image(b64)
				if err != nil {
					return nil, "openrouter", err
				}
				ib := img.Bounds()
				log.Printf("[AI:openrouter] ok model=%s dims=%dx%d (%dms)", c.cfg.OpenRouterModel, ib.Dx(), ib.Dy(), elapsedMs)
				return img, "openrouter", nil
			}
		}
		if len(ch.Message.Content) > 0 {
			var parts []struct {
				Type     string `json:"type"`
				ImageURL *struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if json.Unmarshal(ch.Message.Content, &parts) == nil {
				for _, p := range parts {
					if p.ImageURL == nil {
						continue
					}
					if b64, ok := extractDataURIBase64(p.ImageURL.URL); ok {
						img, err := decodeAndCapBase64Image(b64)
						if err != nil {
							return nil, "openrouter", err
						}
						ib := img.Bounds()
						log.Printf("[AI:openrouter] ok model=%s dims=%dx%d (%dms)", c.cfg.OpenRouterModel, ib.Dx(), ib.Dy(), elapsedMs)
						return img, "openrouter", nil
					}
				}
			}
		}
	}

	log.Printf("[AI:openrouter] model=%s -> HTTP %d (%dms) no image in response", c.cfg.OpenRouterModel, resp.StatusCode, elapsedMs)
	return nil, "openrouter", ErrInvalidAIImage
}

func extractDataURIBase64(rawURL string) (string, bool) {
	u := strings.TrimSpace(rawURL)
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "data:image/") {
		return "", false
	}
	const marker = ";base64,"
	idx := strings.Index(lower, marker)
	if idx < 0 {
		return "", false
	}
	payload := strings.TrimSpace(u[idx+len(marker):])
	if payload == "" {
		return "", false
	}
	return payload, true
}
