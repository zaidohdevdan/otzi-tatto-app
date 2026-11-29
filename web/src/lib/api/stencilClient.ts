import {
  CapturedImage,
  SourceKind,
  StencilAlgorithm,
  StencilParams,
  StencilResult,
} from '../types';
import {
  AI_EXTRACT_TIMEOUT_MS,
  API_BASE,
  MAX_UPLOAD_BYTES,
  REQUEST_TIMEOUT_MS,
  StencilApiError,
  buildHeaders,
} from './httpClient';
import { parsePlanTier } from './planCatalog';

function parseAlgorithmHeader(raw: string | null): StencilAlgorithm {
  if (
    raw === 'original' ||
    raw === 'bw_realism' ||
    raw === 'color_realism' ||
    raw === 'stipple' ||
    raw === 'studio_line' ||
    raw === 'shading_map' ||
    raw === 'blackwork' ||
    raw === 'dotwork'
  ) {
    return raw;
  }
  return 'studio_line';
}

function parseSourceKindHeader(raw: string | null): SourceKind | undefined {
  if (raw === 'paper' || raw === 'flash' || raw === 'photo') return raw;
  return undefined;
}

function parseInkCoverageHeader(raw: string | null): number | undefined {
  if (!raw) return undefined;
  const val = Number(raw);
  return Number.isFinite(val) && val >= 0 && val <= 100 ? val : undefined;
}

export function validateImageForUpload(fileSize: number, mimeType: string) {
  const allowed = ['image/jpeg', 'image/png', 'image/webp', 'image/gif'];
  if (mimeType && !allowed.some((type) => mimeType.startsWith(type))) {
    throw new StencilApiError(
      'Formato não suportado. Envie uma imagem JPG, PNG, WebP ou GIF.'
    );
  }
  if (fileSize > MAX_UPLOAD_BYTES) {
    throw new StencilApiError(
      'A imagem excede o limite de 10 MB. Escolha uma foto menor.'
    );
  }
}

function buildJsonParamsBody(params: StencilParams): string {
  return JSON.stringify({
    threshold: params.threshold,
    invert: params.invert,
    mode: params.mode,
    rotate_deg: params.rotateDeg,
    remove_bg: params.removeBg,
    scale_pct: params.scalePct,
    stroke_width: params.strokeWidth,
    crop: params.crop,
    mirror: params.mirror,
    ...(params.eraseStrokes.length > 0
      ? { erase_strokes: params.eraseStrokes }
      : {}),
  });
}

async function parseStencilResponse(
  response: Response,
  fallbackJobId: string,
  image: CapturedImage,
  startedAt: number
): Promise<StencilResult> {
  const jobId = response.headers.get('X-Stencil-Job-Id') ?? fallbackJobId;
  const algorithm = parseAlgorithmHeader(
    response.headers.get('X-Stencil-Algorithm')
  );
  const sourceKind = parseSourceKindHeader(
    response.headers.get('X-Stencil-Source')
  );
  const inkCoveragePct = parseInkCoverageHeader(
    response.headers.get('X-Stencil-Ink-Pct')
  );
  const aiExtracted = response.headers.get('X-Stencil-AI-Extracted') === 'true';
  const bgRemoved = response.headers.get('X-Stencil-BG-Removed') === 'true';
  const hdExtracted = response.headers.get('X-Stencil-HD') === 'true';
  const aiProvider =
    response.headers.get('X-Stencil-AI-Provider')?.trim() || undefined;
  const aiFallback = response.headers.get('X-Stencil-AI-Fallback') === 'true';
  const tier = parsePlanTier(response.headers.get('X-Stencil-Tier'));
  const lockedHeader = response.headers.get('X-Stencil-Locked');
  const locked = lockedHeader !== null ? lockedHeader === 'true' : undefined;

  const blob = await response.blob();
  const previewUrl = URL.createObjectURL(blob);

  const widthHeader = Number(response.headers.get('X-Stencil-Width-Px'));
  const widthPx =
    Number.isFinite(widthHeader) && widthHeader > 0 ? widthHeader : 576;
  const heightHeader = Number(response.headers.get('X-Stencil-Height-Px'));
  const heightPx =
    Number.isFinite(heightHeader) && heightHeader > 0
      ? heightHeader
      : Math.round((image.height / Math.max(image.width, 1)) * widthPx);

  return {
    jobId,
    previewUrl,
    blob,
    widthPx,
    heightPx,
    processingMs: Date.now() - startedAt,
    algorithm,
    ...(sourceKind ? { sourceKind } : {}),
    ...(inkCoveragePct !== undefined ? { inkCoveragePct } : {}),
    ...(aiExtracted ? { aiExtracted: true } : {}),
    ...(bgRemoved ? { bgRemoved: true } : {}),
    ...(hdExtracted ? { hdExtracted: true } : {}),
    ...(aiProvider ? { aiProvider } : {}),
    ...(aiFallback ? { aiFallback: true } : {}),
    ...(tier ? { tier } : {}),
    ...(locked !== undefined ? { locked } : {}),
  };
}

export async function generateStencil(
  image: CapturedImage,
  params: StencilParams
): Promise<StencilResult> {
  validateImageForUpload(image.fileSize, image.mimeType);

  const formData = new FormData();
  formData.append('image', image.file, image.file.name || 'art.jpg');
  formData.append('threshold', String(params.threshold));
  formData.append('invert', String(params.invert));
  formData.append('mode', params.mode);
  formData.append('rotate_deg', String(params.rotateDeg));
  formData.append('remove_bg', String(params.removeBg));
  formData.append('scale_pct', String(params.scalePct));
  formData.append('stroke_width', String(params.strokeWidth));
  if (params.crop) formData.append('crop', JSON.stringify(params.crop));
  formData.append('mirror', String(params.mirror));
  if (params.eraseStrokes.length > 0) {
    formData.append('erase_strokes', JSON.stringify(params.eraseStrokes));
  }

  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  const startedAt = Date.now();

  try {
    const response = await fetch(`${API_BASE}/api/v1/stencil`, {
      method: 'POST',
      credentials: 'include',
      headers: buildHeaders(undefined, true),
      body: formData,
      signal: controller.signal,
    });
    if (!response.ok) {
      const msg = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        msg || 'Não foi possível processar o decalque.',
        response.status
      );
    }
    return await parseStencilResponse(
      response,
      `local-${Date.now()}`,
      image,
      startedAt
    );
  } catch (err: unknown) {
    if (err instanceof StencilApiError) throw err;
    if (err instanceof Error && err.name === 'AbortError') {
      throw new StencilApiError(
        'O processamento demorou mais que o esperado. Tente novamente.'
      );
    }
    throw new StencilApiError(
      'Sem conexão com o estúdio Ötzi. Verifique se o servidor está ativo.'
    );
  } finally {
    clearTimeout(timeoutId);
  }
}

export async function reprocessStencil(
  jobId: string,
  image: CapturedImage,
  params: StencilParams
): Promise<StencilResult> {
  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  const startedAt = Date.now();

  try {
    const response = await fetch(
      `${API_BASE}/api/v1/stencil/${encodeURIComponent(jobId)}/reprocess`,
      {
        method: 'POST',
        credentials: 'include',
        headers: buildHeaders({ 'Content-Type': 'application/json' }, true),
        body: buildJsonParamsBody(params),
        signal: controller.signal,
      }
    );
    if (!response.ok) {
      const msg = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        msg || 'Erro ao ajustar o decalque.',
        response.status
      );
    }
    return await parseStencilResponse(response, jobId, image, startedAt);
  } catch (err: unknown) {
    if (err instanceof StencilApiError) throw err;
    throw new StencilApiError('Não foi possível atualizar o preview.');
  } finally {
    clearTimeout(timeoutId);
  }
}

async function callStencilAI(
  actionPath: 'extract-ai' | 'remove-bg',
  jobId: string,
  image: CapturedImage,
  params: StencilParams,
  fallbackError: string
): Promise<StencilResult> {
  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), AI_EXTRACT_TIMEOUT_MS);
  const startedAt = Date.now();

  try {
    const response = await fetch(
      `${API_BASE}/api/v1/stencil/${encodeURIComponent(jobId)}/${actionPath}`,
      {
        method: 'POST',
        credentials: 'include',
        headers: buildHeaders({ 'Content-Type': 'application/json' }, true),
        body: buildJsonParamsBody(params),
        signal: controller.signal,
      }
    );
    if (!response.ok) {
      const msg = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(msg || fallbackError, response.status);
    }
    return await parseStencilResponse(response, jobId, image, startedAt);
  } catch (err: unknown) {
    if (err instanceof StencilApiError) throw err;
    if (err instanceof Error && err.name === 'AbortError') {
      throw new StencilApiError(
        'A operação com IA excedeu o tempo limite. Tente novamente.'
      );
    }
    throw new StencilApiError('Sem conexão para operação com IA.');
  } finally {
    clearTimeout(timeoutId);
  }
}

export async function extractTattooWithAI(
  jobId: string,
  image: CapturedImage,
  params: StencilParams
): Promise<StencilResult> {
  return callStencilAI(
    'extract-ai',
    jobId,
    image,
    params,
    'Não foi possível extrair a arte com IA.'
  );
}

export async function removeBackgroundWithAI(
  jobId: string,
  image: CapturedImage,
  params: StencilParams
): Promise<StencilResult> {
  return callStencilAI(
    'remove-bg',
    jobId,
    image,
    params,
    'Não foi possível remover o fundo com IA.'
  );
}
