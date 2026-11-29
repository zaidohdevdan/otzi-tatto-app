package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"otzi-tattoo-api/internal/ai"
	"otzi-tattoo-api/internal/plan"
	"otzi-tattoo-api/internal/stencil"
	"otzi-tattoo-api/internal/store"
)

func quotaExhaustedMessage(res plan.QuotaConsumeResult) string {
	switch res.ExhaustedReason {
	case plan.QuotaExhaustedLifetime:
		return "Seus 2 créditos gratuitos de IA foram usados. Assine Plus ou Pro para liberar até 180 usos/mês."
	case plan.QuotaExhaustedDaily:
		return "Limite diário de segurança de IA atingido hoje. Seu saldo mensal segue reservado para amanhã."
	default:
		return "Sua franquia mensal de IA foi atingida. Faça upgrade para o plano Pro para continuar."
	}
}

func (s *Server) handleCreateStencil(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.stdLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [UPLOAD] rate-limited", reqID)
		http.Error(w, "Muitas requisições. Aguarde um instante e tente novamente.", http.StatusTooManyRequests)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	r = r.WithContext(ctx)

	r.Body = http.MaxBytesReader(w, r.Body, maxMultipart)
	if err := r.ParseMultipartForm(stencil.MaxImageBytes); err != nil {
		log.Printf("[REQ #%04d] [UPLOAD] invalid multipart: %v", reqID, err)
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, stencil.ErrImageTooLarge.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Requisição inválida. Envie a imagem em multipart/form-data.", http.StatusBadRequest)
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("image")
	if err != nil {
		log.Printf("[REQ #%04d] [UPLOAD] missing 'image' field", reqID)
		http.Error(w, "Campo 'image' obrigatório.", http.StatusBadRequest)
		return
	}
	defer file.Close()

	if header.Size > stencil.MaxImageBytes {
		log.Printf("[REQ #%04d] [UPLOAD] file too large: %dB", reqID, header.Size)
		http.Error(w, stencil.ErrImageTooLarge.Error(), http.StatusRequestEntityTooLarge)
		return
	}

	params := stencil.Params{
		Threshold:      parseIntDefault(r.FormValue("threshold"), 0),
		Invert:         parseBoolDefault(r.FormValue("invert"), false),
		PrinterWidthMM: parseWidthMM(r.FormValue("width_mm")),
		Mode:           parseMode(r.FormValue("mode")),
		RotateDeg:      parseRotateDeg(parseIntRaw(r.FormValue("rotate_deg"), 0)),
		// Background removal is exclusively handled via authenticated, quota-metered AI endpoints.
		RemoveBg:     false,
		ScalePct:     parseScalePct(parseIntRaw(r.FormValue("scale_pct"), 100)),
		StrokeWidth:  parseStrokeWidth(parseIntRaw(r.FormValue("stroke_width"), 0)),
		Crop:         parseCropJSON(r.FormValue("crop")),
		Paper:        parsePaper(r.FormValue("paper")),
		Mirror:       parseBoolDefault(r.FormValue("mirror"), false),
		EraseStrokes: parseEraseStrokesJSON(r.FormValue("erase_strokes")),
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	log.Printf("[REQ #%04d] [UPLOAD] ext=%q size=%dB mode=%s width_mm=%d paper=%s remove_bg=%v rotate=%d scale=%d%%",
		reqID, ext, header.Size, params.Mode, params.PrinterWidthMM, params.Paper, params.RemoveBg, params.RotateDeg, params.ScalePct)

	subjectKey, _, authErr := s.resolveIdentity(r)
	if authErr != nil {
		log.Printf("[REQ #%04d] [UPLOAD] unauthorized err=%v", reqID, authErr)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	planStatus := s.plans.GetStatus(subjectKey)
	if !planStatus.Entitlements.AllowAllStyles && params.Mode != stencil.ModeStudioLine && params.Mode != stencil.ModeOriginal {
		log.Printf("[REQ #%04d] [UPLOAD] blocked mode=%s on tier=%s", reqID, params.Mode, planStatus.Tier)
		http.Error(w, "Este refino é exclusivo dos planos Plus e Pro.", http.StatusPaymentRequired)
		return
	}
	params.HDMode = planStatus.Entitlements.AllowHDExtract

	res, prep, err := stencil.ProcessContext(ctx, file, params)
	if err != nil {
		log.Printf("[REQ #%04d] [STENCIL] error=%v", reqID, err)
		switch {
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			http.Error(w, "O processamento excedeu o tempo limite.", http.StatusGatewayTimeout)
		case errors.Is(err, stencil.ErrImageTooLarge), errors.Is(err, stencil.ErrImageDimensionsTooLarge):
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		case errors.Is(err, stencil.ErrInvalidImage):
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			http.Error(w, "Não foi possível processar o decalque. Tente novamente.", http.StatusInternalServerError)
		}
		return
	}

	if ctx.Err() != nil {
		log.Printf("[REQ #%04d] [STENCIL] timeout after process", reqID)
		http.Error(w, "O processamento excedeu o tempo limite.", http.StatusGatewayTimeout)
		return
	}

	jobID := s.jobs.SaveForOwner(subjectKey, prep)
	log.Printf("[REQ #%04d] [STENCIL] saved job=%s subject=%s tier=%s hd=%v source=%s algo=%s dims=%dx%d ink=%.1f%% ms=%d",
		reqID, jobID, subjectKey, planStatus.Tier, params.HDMode, res.SourceKind, res.Algorithm, res.WidthPx, res.HeightPx, res.InkCoveragePct, res.ProcessingMs)
	writeStencilResponse(w, jobID, res, planStatus)
}

func (s *Server) handleReprocessStencil(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.stdLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [REPROCESS] rate-limited", reqID)
		http.Error(w, "Muitas requisições. Aguarde um instante e tente novamente.", http.StatusTooManyRequests)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()

	jobID := r.PathValue("jobId")
	if !isValidJobID(jobID) {
		log.Printf("[REQ #%04d] [REPROCESS] invalid jobId=%q", reqID, jobID)
		http.Error(w, "Identificador de decalque inválido.", http.StatusBadRequest)
		return
	}

	subjectKey, _, authErr := s.resolveIdentity(r)
	if authErr != nil {
		log.Printf("[REQ #%04d] [REPROCESS] unauthorized job=%s err=%v", reqID, jobID, authErr)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}

	prep, ok := s.jobs.GetForOwner(jobID, subjectKey, anonOwnerKey(r))
	if !ok {
		log.Printf("[REQ #%04d] [REPROCESS] job expired/not found job=%s subject=%s", reqID, jobID, subjectKey)
		http.Error(w, "Sessão de decalque expirada. Envie a foto novamente.", http.StatusNotFound)
		return
	}

	var req reprocessRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReprocessBodyBytes)).Decode(&req); err != nil {
		log.Printf("[REQ #%04d] [REPROCESS] invalid JSON job=%s err=%v", reqID, jobID, err)
		http.Error(w, "JSON inválido para ajuste de limiar.", http.StatusBadRequest)
		return
	}

	params := req.toStencilParams()
	planStatus := s.plans.GetStatus(subjectKey)
	if !planStatus.Entitlements.AllowAllStyles && params.Mode != stencil.ModeStudioLine && params.Mode != stencil.ModeOriginal {
		log.Printf("[REQ #%04d] [REPROCESS] blocked mode=%s on tier=%s", reqID, params.Mode, planStatus.Tier)
		http.Error(w, "Este refino é exclusivo dos planos Plus e Pro.", http.StatusPaymentRequired)
		return
	}
	params.HDMode = planStatus.Entitlements.AllowHDExtract
	log.Printf("[REQ #%04d] [REPROCESS] job=%s tier=%s hd=%v mode=%s threshold=%d width_mm=%d paper=%s mirror=%v remove_bg=%v rotate=%d scale=%d%% strokes=%d",
		reqID, jobID, planStatus.Tier, params.HDMode, params.Mode, params.Threshold, params.PrinterWidthMM, params.Paper, params.Mirror, params.RemoveBg, params.RotateDeg, params.ScalePct, len(params.EraseStrokes))

	res, err := stencil.RenderFromPreparedContext(ctx, prep, params)
	if err != nil {
		log.Printf("[REQ #%04d] [REPROCESS] error job=%s err=%v", reqID, jobID, err)
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			http.Error(w, "O processamento excedeu o tempo limite.", http.StatusGatewayTimeout)
			return
		}
		http.Error(w, "Erro ao ajustar o limiar do decalque.", http.StatusInternalServerError)
		return
	}

	log.Printf("[REQ #%04d] [REPROCESS] ok job=%s tier=%s algo=%s dims=%dx%d ink=%.1f%% ms=%d",
		reqID, jobID, planStatus.Tier, res.Algorithm, res.WidthPx, res.HeightPx, res.InkCoveragePct, res.ProcessingMs)
	writeStencilResponse(w, jobID, res, planStatus)
}

func (s *Server) handleExtractAI(w http.ResponseWriter, r *http.Request) {
	s.handleAIOperation(w, r, "")
}

func (s *Server) handleRemoveBackgroundAI(w http.ResponseWriter, r *http.Request) {
	s.handleAIOperation(w, r, ai.TaskRemoveBackground)
}

func (s *Server) handleAIOperation(w http.ResponseWriter, r *http.Request, forcedTask ai.ExtractTask) {
	reqID := reqIDFromContext(r.Context())
	if !s.aiLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [EXTRACT-AI] rate-limited", reqID)
		http.Error(w, "Muitas requisições de IA. Aguarde um minuto e tente novamente.", http.StatusTooManyRequests)
		return
	}

	if s.extractor == nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] unconfigured", reqID)
		http.Error(w, "Serviço de IA não configurado no servidor. Defina OPENAI_API_KEY ou GEMINI_API_KEY.", http.StatusServiceUnavailable)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), aiExtractTimeout)
	defer cancel()

	jobID := r.PathValue("jobId")
	if !isValidJobID(jobID) {
		log.Printf("[REQ #%04d] [EXTRACT-AI] invalid jobId=%q", reqID, jobID)
		http.Error(w, "Identificador de decalque inválido.", http.StatusBadRequest)
		return
	}

	subjectKey, user, authErr := s.resolveIdentity(r)
	if authErr != nil {
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	if user == nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] anonymous denied subject=%s", reqID, subjectKey)
		http.Error(w, "Crie uma conta gratuita ou faça login para usar a IA.", http.StatusUnauthorized)
		return
	}

	prep, ok := s.jobs.GetForOwner(jobID, subjectKey, anonOwnerKey(r))
	if !ok {
		log.Printf("[REQ #%04d] [EXTRACT-AI] job expired/not found job=%s", reqID, jobID)
		http.Error(w, "Sessão de decalque expirada. Envie a foto novamente.", http.StatusNotFound)
		return
	}
	if prep.Source == nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] source missing job=%s", reqID, jobID)
		http.Error(w, "Imagem original indisponível nesta sessão.", http.StatusBadRequest)
		return
	}

	rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxReprocessBodyBytes))
	if err != nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] read body error job=%s err=%v", reqID, jobID, err)
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "Parâmetros excedem o limite permitido.", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Erro ao ler parâmetros da requisição.", http.StatusBadRequest)
		return
	}

	var req reprocessRequest
	if len(bytes.TrimSpace(rawBody)) > 0 {
		if err := json.Unmarshal(rawBody, &req); err != nil {
			log.Printf("[REQ #%04d] [EXTRACT-AI] invalid JSON job=%s err=%v", reqID, jobID, err)
			http.Error(w, "JSON inválido para operação com IA.", http.StatusBadRequest)
			return
		}
	}

	task := parseAITask(req.Task, forcedTask)
	if forcedTask != "" {
		task = forcedTask
	}

	started := time.Now()
	userParams := req.toStencilParams()
	planStatus := s.plans.GetStatus(subjectKey)
	if !planStatus.Entitlements.AllowAllStyles && userParams.Mode != stencil.ModeStudioLine && userParams.Mode != stencil.ModeOriginal {
		log.Printf("[REQ #%04d] [EXTRACT-AI] blocked mode=%s on tier=%s", reqID, userParams.Mode, planStatus.Tier)
		http.Error(w, "Este refino é exclusivo dos planos Plus e Pro.", http.StatusPaymentRequired)
		return
	}
	if req.HD != nil && *req.HD && !planStatus.Entitlements.AllowHDExtract {
		log.Printf("[REQ #%04d] [EXTRACT-AI] blocked hd=true on tier=%s", reqID, planStatus.Tier)
		http.Error(w, "Extração HD Estúdio IA é exclusiva do plano Pro.", http.StatusPaymentRequired)
		return
	}
	hdMode := planStatus.Entitlements.AllowHDExtract
	if req.HD != nil && !*req.HD {
		hdMode = false
	}
	oriented := stencil.ApplyCrop(stencil.ApplyRotate(prep.Source, userParams.RotateDeg), userParams.Crop)

	// Optimization 3: short-circuit clean paper drawings or digital flash art deterministically (0 LLM tokens).
	isCleanArt := (prep.Kind == stencil.SourcePaper || prep.Kind == stencil.SourceFlash) &&
		!stencil.HasDarkOrTexturedBorder(prep.ColorImg, prep.BaseGray) &&
		userParams.Crop == nil && userParams.RotateDeg == 0
	if isCleanArt {
		detParams := userParams
		detParams.RotateDeg = 0
		detParams.Crop = nil
		detParams.RemoveBg = true
		detParams.EraseStrokes = nil
		detParams.HDMode = hdMode

		res, detPrep, err := stencil.ProcessImageContext(ctx, oriented, detParams)
		if err == nil {
			detJobID := s.jobs.SaveForOwner(subjectKey, detPrep)
			log.Printf("[REQ #%04d] [EXTRACT-AI] deterministic_bypass task=%s job=%s kind=%s tier=%s hd=%v ms=%d",
				reqID, task, detJobID, prep.Kind, planStatus.Tier, hdMode, time.Since(started).Milliseconds())
			w.Header().Set("X-Stencil-AI-Extracted", "true")
			if task == ai.TaskRemoveBackground {
				w.Header().Set("X-Stencil-BG-Removed", "true")
			}
			w.Header().Set("X-Stencil-AI-Provider", "deterministic")
			w.Header().Set("X-Stencil-AI-Remaining", strconv.Itoa(planStatus.AIRemainingToday))
			w.Header().Set("X-Stencil-AI-Period-Remaining", strconv.Itoa(planStatus.AIRemainingPeriod))
			writeStencilResponse(w, detJobID, res, planStatus)
			return
		}
	}

	// Optimization 4: server-side tenant + task scoped SHA-256 AI cache + singleflight deduplication.
	cacheKey := store.HashScopedTaskImageKey(subjectKey, string(task), oriented, hdMode)
	var (
		extractedImg      image.Image
		provider          string
		aiRemainingToday  int
		aiRemainingPeriod int
		cacheHit          bool
	)
	if cachedImg, cachedProv, ok := s.aiCache.Get(cacheKey); ok {
		extractedImg = cachedImg
		provider = cachedProv
		aiRemainingToday = planStatus.AIRemainingToday
		aiRemainingPeriod = planStatus.AIRemainingPeriod
		cacheHit = true
		log.Printf("[REQ #%04d] [EXTRACT-AI] cache_hit task=%s job=%s tier=%s hd=%v provider=%s key=%s",
			reqID, task, jobID, planStatus.Tier, hdMode, provider, cacheKey[:12])
	} else {
		aiCallNow := time.Now()
		globalUsed, globalCap, globalOK := s.aiGlobalGuard.TryAcquire(aiCallNow)
		if !globalOK {
			log.Printf("[REQ #%04d] [EXTRACT-AI] [ALERT] global daily cap reached used=%d cap=%d", reqID, globalUsed, globalCap)
			http.Error(w, "Limite diário global de segurança da IA atingido hoje. Tente novamente amanhã.", http.StatusServiceUnavailable)
			return
		}
		if globalCap > 0 && globalUsed*5 >= globalCap*4 {
			log.Printf("[REQ #%04d] [EXTRACT-AI] [ALERT] global daily AI usage high used=%d cap=%d", reqID, globalUsed, globalCap)
		}

		quotaRes := s.plans.ConsumeAIQuotaDetailed(subjectKey)
		if !quotaRes.Allowed {
			s.aiGlobalGuard.Release(aiCallNow)
			log.Printf("[REQ #%04d] [EXTRACT-AI] quota exhausted task=%s subject=%s tier=%s reason=%s", reqID, task, subjectKey, planStatus.Tier, quotaRes.ExhaustedReason)
			http.Error(w, quotaExhaustedMessage(quotaRes), http.StatusPaymentRequired)
			return
		}
		aiRemainingToday = quotaRes.RemainingToday
		aiRemainingPeriod = quotaRes.RemainingPeriod

		log.Printf("[REQ #%04d] [EXTRACT-AI] start task=%s job=%s tier=%s hd=%v rem_day=%d rem_period=%d provider=%s mode=%s rotate=%d has_crop=%v",
			reqID, task, jobID, planStatus.Tier, hdMode, aiRemainingToday, aiRemainingPeriod, s.extractor.ProviderName(), userParams.Mode, userParams.RotateDeg, userParams.Crop != nil)

		aiStart := time.Now()
		extractedImg, provider, cacheHit, err = s.aiCache.DoForOwner(ctx, subjectKey, cacheKey, func(callCtx context.Context) (image.Image, string, error) {
			if hdExt, ok := s.extractor.(ai.HDTattooExtractor); ok {
				return hdExt.ExtractTattooWithOptions(callCtx, oriented, ai.ExtractOptions{HD: hdMode, Task: task})
			}
			return s.extractor.ExtractTattoo(callCtx, oriented)
		})
		if err != nil {
			// Refund reserved AI credit and release global counter when upstream provider fails or times out.
			s.aiGlobalGuard.Release(aiCallNow)
			s.plans.RefundAIQuota(subjectKey, quotaRes.IsLifetime)
			log.Printf("[REQ #%04d] [EXTRACT-AI] failed+refunded task=%s job=%s provider=%s err=%v", reqID, task, jobID, s.extractor.ProviderName(), err)
			switch {
			case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
				http.Error(w, "A operação com IA excedeu o tempo limite. Seu crédito foi preservado — tente novamente.", http.StatusGatewayTimeout)
			case errors.Is(err, ai.ErrRateLimited):
				http.Error(w, "Limite temporário do provedor de IA atingido. Seu crédito foi preservado — tente novamente em instantes.", http.StatusTooManyRequests)
			case errors.Is(err, ai.ErrUpstreamAuth):
				http.Error(w, "Chave da API de IA inválida ou sem permissão no servidor.", http.StatusBadGateway)
			case errors.Is(err, ai.ErrNotConfigured):
				http.Error(w, "Serviço de IA não configurada no servidor.", http.StatusServiceUnavailable)
			case errors.Is(err, ai.ErrInvalidAIImage):
				http.Error(w, "A IA não retornou uma imagem válida. Seu crédito foi preservado — tente novamente.", http.StatusBadGateway)
			default:
				http.Error(w, "Não foi possível concluir a operação com IA. Seu crédito foi preservado — tente novamente.", http.StatusBadGateway)
			}
			return
		}
		extBounds := extractedImg.Bounds()
		log.Printf("[REQ #%04d] [EXTRACT-AI] ai_done task=%s job=%s provider=%s hit=%v bounds=%dx%d elapsed=%dms",
			reqID, task, jobID, provider, cacheHit, extBounds.Dx(), extBounds.Dy(), time.Since(aiStart).Milliseconds())
	}

	renderParams := userParams
	renderParams.RotateDeg = 0
	renderParams.Crop = nil
	renderParams.RemoveBg = false
	renderParams.EraseStrokes = nil
	renderParams.HDMode = hdMode

	res, aiPrep, err := stencil.ProcessImageContext(ctx, extractedImg, renderParams)
	if err != nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] post-process error job=%s err=%v", reqID, jobID, err)
		switch {
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			http.Error(w, "O processamento pós-IA excedeu o tempo limite.", http.StatusGatewayTimeout)
		case errors.Is(err, stencil.ErrInvalidImage):
			http.Error(w, "A IA retornou uma imagem incompatível.", http.StatusBadGateway)
		default:
			http.Error(w, "Erro ao converter a arte processada em decalque.", http.StatusInternalServerError)
		}
		return
	}

	aiJobID := s.jobs.SaveForOwner(subjectKey, aiPrep)
	log.Printf("[REQ #%04d] [EXTRACT-AI] rendered task=%s ai_job=%s tier=%s algo=%s dims=%dx%d ink=%.1f%% total_ms=%d",
		reqID, task, aiJobID, planStatus.Tier, res.Algorithm, res.WidthPx, res.HeightPx, res.InkCoveragePct, time.Since(started).Milliseconds())
	w.Header().Set("X-Stencil-AI-Extracted", "true")
	if task == ai.TaskRemoveBackground {
		w.Header().Set("X-Stencil-BG-Removed", "true")
	}
	w.Header().Set("X-Stencil-AI-Remaining", strconv.Itoa(aiRemainingToday))
	w.Header().Set("X-Stencil-AI-Period-Remaining", strconv.Itoa(aiRemainingPeriod))
	if cacheHit {
		w.Header().Set("X-Stencil-AI-Cache", "hit")
	} else {
		w.Header().Set("X-Stencil-AI-Cache", "miss")
	}
	if provider != "" {
		w.Header().Set("X-Stencil-AI-Provider", provider)
	}
	configuredProvider := ""
	if s.extractor != nil {
		configuredProvider = s.extractor.ProviderName()
	}
	isSemanticFallback := provider == "gemini_vision" || provider == "qwen_vision" || provider == "deterministic"
	if provider != "" && configuredProvider != "" && provider != configuredProvider && isSemanticFallback {
		w.Header().Set("X-Stencil-AI-Fallback", "true")
	}
	writeStencilResponse(w, aiJobID, res, planStatus)
}

func writeStencilResponse(w http.ResponseWriter, jobID string, res *stencil.Result, status plan.Status) {
	pngBytes := res.PNGBytes
	locked := status.Entitlements.ImageLocked
	if status.Entitlements.Watermark {
		if wm, err := stencil.ApplyDemoWatermark(pngBytes); err == nil {
			pngBytes = wm
		} else {
			log.Printf("[WATERMARK] error job=%s err=%v", jobID, err)
		}
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Stencil-Job-Id", jobID)
	w.Header().Set("X-Stencil-Algorithm", string(res.Algorithm))
	w.Header().Set("X-Stencil-Source", string(res.SourceKind))
	w.Header().Set("X-Stencil-Ink-Pct", strconv.FormatFloat(res.InkCoveragePct, 'f', 1, 64))
	w.Header().Set("X-Stencil-Processing-Ms", strconv.FormatInt(res.ProcessingMs, 10))
	w.Header().Set("X-Stencil-Width-Px", strconv.Itoa(res.WidthPx))
	w.Header().Set("X-Stencil-Height-Px", strconv.Itoa(res.HeightPx))
	w.Header().Set("X-Stencil-Tier", string(status.Tier))
	w.Header().Set("X-Stencil-Locked", strconv.FormatBool(locked))
	w.Header().Set("X-Stencil-HD", strconv.FormatBool(status.Entitlements.AllowHDExtract))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pngBytes)
}
