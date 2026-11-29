package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func escapePathSegments(raw string) string {
	parts := strings.Split(strings.TrimPrefix(raw, "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func cloudflareOutputDims(src image.Image, hd bool) (int, int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		if hd {
			return 1024, 1024
		}
		return 768, 768
	}
	maxTarget := 768.0
	if hd {
		maxTarget = 1024.0
	}
	long := float64(w)
	if float64(h) > long {
		long = float64(h)
	}
	scale := maxTarget / long
	round16 := func(v float64) int {
		r := int((v+8.0)/16.0) * 16
		if r < 512 {
			r = 512
		}
		if r > 1024 {
			r = 1024
		}
		return r
	}
	return round16(float64(w) * scale), round16(float64(h) * scale)
}

func (c *Client) extractCloudflare(ctx context.Context, src image.Image, opts ExtractOptions) (image.Image, string, error) {
	pngBytes, err := encodeSourcePNGWithCap(src, maxCloudflareInputSide)
	if err != nil {
		return nil, "cloudflare", err
	}
	outW, outH := cloudflareOutputDims(src, opts.HD)

	models := []string{c.cfg.CloudflareModel}
	if opts.HD && c.cfg.CloudflareProModel != "" && c.cfg.CloudflareProModel != c.cfg.CloudflareModel {
		models = []string{c.cfg.CloudflareProModel, c.cfg.CloudflareModel}
	}

	var lastErr error
	for idx, modelName := range models {
		img, callErr := c.callCloudflareImageModel(ctx, modelName, pngBytes, outW, outH, opts)
		if callErr == nil {
			return img, "cloudflare", nil
		}
		lastErr = callErr
		if idx+1 < len(models) && !errors.Is(callErr, ErrUpstreamAuth) && ctx.Err() == nil {
			log.Printf("[AI:cloudflare] model=%s failed (%v), cascading to next model=%s", modelName, callErr, models[idx+1])
			continue
		}
		break
	}
	return nil, "cloudflare", lastErr
}

func (c *Client) callCloudflareImageModel(ctx context.Context, modelName string, pngBytes []byte, width, height int, opts ExtractOptions) (image.Image, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	fields := map[string]string{
		"prompt": cloudflarePromptForOptions(opts),
		"width":  strconv.Itoa(width),
		"height": strconv.Itoa(height),
	}
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			return nil, fmt.Errorf("%w: falha ao montar formulário Cloudflare", ErrUpstreamFailed)
		}
	}

	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", `form-data; name="input_image_0"; filename="tattoo.png"`)
	partHeader.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return nil, fmt.Errorf("%w: falha ao anexar imagem Cloudflare", ErrUpstreamFailed)
	}
	if _, err := part.Write(pngBytes); err != nil {
		return nil, fmt.Errorf("%w: falha ao gravar imagem Cloudflare", ErrUpstreamFailed)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("%w: falha ao finalizar requisição Cloudflare", ErrUpstreamFailed)
	}

	endpoint := fmt.Sprintf("%s/accounts/%s/ai/run/%s",
		c.cfg.CloudflareBaseURL, url.PathEscape(c.cfg.CloudflareAccountID), escapePathSegments(modelName))
	log.Printf("[AI:cloudflare] calling model=%s task=%s hd=%v dims=%dx%d payload_bytes=%d",
		modelName, opts.Task, opts.HD, width, height, body.Len())
	callStart := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, fmt.Errorf("%w: URL Cloudflare inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.cfg.CloudflareAPIToken)

	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("[AI:cloudflare] model=%s -> network err (%dms): %v", modelName, time.Since(callStart).Milliseconds(), err)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: erro de rede com Cloudflare AI", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		log.Printf("[AI:cloudflare] model=%s -> HTTP %d read err (%dms): %v", modelName, resp.StatusCode, elapsedMs, err)
		return nil, fmt.Errorf("%w: erro ao ler resposta da Cloudflare AI", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("cloudflare", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:cloudflare] model=%s -> HTTP %d (%dms) err=%v", modelName, resp.StatusCode, elapsedMs, err)
		return nil, err
	}
	c.usageCalls.Add(1)

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "image/") {
		img, err := decodeAndCapRawImage(respBytes)
		if err != nil {
			return nil, err
		}
		if opts.Task == TaskExtractTattoo {
			img = cleanAIWhitePaperHalo(img)
		}
		ib := img.Bounds()
		log.Printf("[AI:cloudflare] ok model=%s dims=%dx%d (%dms)", modelName, ib.Dx(), ib.Dy(), elapsedMs)
		return img, nil
	}

	var parsed struct {
		Success *bool `json:"success"`
		Result  struct {
			Image string `json:"image"`
		} `json:"result"`
		Image  string `json:"image"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("%w: resposta JSON inválida da Cloudflare AI", ErrUpstreamFailed)
	}
	if parsed.Success != nil && !*parsed.Success {
		msg := "cloudflare request failed"
		if len(parsed.Errors) > 0 && strings.TrimSpace(parsed.Errors[0].Message) != "" {
			msg = strings.TrimSpace(parsed.Errors[0].Message)
		}
		return nil, fmt.Errorf("%w: cloudflare (%s)", ErrUpstreamFailed, msg)
	}
	b64 := strings.TrimSpace(parsed.Result.Image)
	if b64 == "" {
		b64 = strings.TrimSpace(parsed.Image)
	}
	if idx := strings.Index(b64, ";base64,"); idx >= 0 {
		b64 = b64[idx+len(";base64,"):]
	}
	if b64 == "" {
		log.Printf("[AI:cloudflare] model=%s -> HTTP %d (%dms) no image in response", modelName, resp.StatusCode, elapsedMs)
		return nil, ErrInvalidAIImage
	}

	img, err := decodeAndCapBase64Image(b64)
	if err != nil {
		return nil, err
	}
	if opts.Task == TaskExtractTattoo {
		img = cleanAIWhitePaperHalo(img)
	}
	ib := img.Bounds()
	log.Printf("[AI:cloudflare] ok model=%s dims=%dx%d (%dms)", modelName, ib.Dx(), ib.Dy(), elapsedMs)
	return img, nil
}
