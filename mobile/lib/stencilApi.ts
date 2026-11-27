import { Platform } from 'react-native';
import { File as ExpoFile } from 'expo-file-system';
import {
  AuthUser,
  BillingMode,
  CapturedImage,
  PlanEntitlements,
  PlanStatus,
  PlanTier,
  SourceKind,
  StencilAlgorithm,
  StencilParams,
  StencilResult,
  SubscriptionStatus,
} from './types';

let sessionClientId = '';
let authToken: string | null = null;

export function setClientId(id: string): void {
  const trimmed = id.trim();
  if (trimmed.length >= 4) {
    sessionClientId = trimmed;
  }
}

export function getClientId(): string {
  if (!sessionClientId) {
    const rand = Math.random().toString(36).slice(2, 10);
    sessionClientId = `otzi_${Date.now().toString(36)}_${rand}`;
  }
  return sessionClientId;
}

export function setAuthToken(token: string | null): void {
  authToken = token && token.trim().length > 0 ? token.trim() : null;
}

export function getAuthToken(): string | null {
  return authToken;
}

function buildClientHeaders(
  extra?: Record<string, string>
): Record<string, string> {
  return {
    ...extra,
    'X-Otzi-Client-Id': getClientId(),
    ...(authToken ? { Authorization: `Bearer ${authToken}` } : {}),
  };
}

function buildPlanCatalog(): PlanEntitlements[] {
  return [
    {
      tier: 'demo',
      label: 'Demo',
      priceMonthlyBrl: 'Grátis',
      watermark: true,
      imageLocked: true,
      allowExport: false,
      allowPrint: false,
      allowAllStyles: false,
      allowHdExtract: false,
      dailyAiQuota: 3,
    },
    {
      tier: 'plus',
      label: 'Plus',
      priceMonthlyBrl: 'R$ 29,90/mês',
      watermark: false,
      imageLocked: false,
      allowExport: true,
      allowPrint: true,
      allowAllStyles: true,
      allowHdExtract: false,
      dailyAiQuota: 100,
    },
    {
      tier: 'pro',
      label: 'Pro',
      priceMonthlyBrl: 'R$ 59,90/mês',
      watermark: false,
      imageLocked: false,
      allowExport: true,
      allowPrint: true,
      allowAllStyles: true,
      allowHdExtract: true,
      dailyAiQuota: 500,
    },
  ];
}

export const DEFAULT_DEMO_PLAN: PlanStatus = {
  tier: 'demo',
  entitlements: buildPlanCatalog()[0],
  aiUsedToday: 0,
  aiRemainingToday: 3,
  plans: buildPlanCatalog(),
};

function parsePlanTierHeader(raw: string | null): PlanTier | undefined {
  if (raw === 'demo' || raw === 'plus' || raw === 'pro') {
    return raw;
  }
  return undefined;
}

function parseBillingMode(raw: unknown): BillingMode | undefined {
  if (raw === 'mock' || raw === 'revenuecat') {
    return raw;
  }
  return undefined;
}

function parseSubscriptionStatus(raw: unknown): SubscriptionStatus | undefined {
  if (
    raw === 'active' ||
    raw === 'canceled' ||
    raw === 'expired' ||
    raw === 'billing_issue'
  ) {
    return raw;
  }
  return undefined;
}

function parsePlanStatusPayload(raw: unknown): PlanStatus {
  const data = (raw ?? {}) as Record<string, unknown>;
  const tier =
    parsePlanTierHeader(typeof data.tier === 'string' ? data.tier : null) ??
    'demo';
  const catalog = buildPlanCatalog();
  const entRaw = (data.entitlements ?? {}) as Record<string, unknown>;
  const fallbackEnt = catalog.find((c) => c.tier === tier) ?? catalog[0];
  const plansRaw = Array.isArray(data.plans) ? data.plans : [];
  const plans: PlanEntitlements[] =
    plansRaw.length === 3
      ? plansRaw.map((item, idx) => {
          const r = item as Record<string, unknown>;
          const fb = catalog[idx];
          return {
            tier:
              parsePlanTierHeader(typeof r.tier === 'string' ? r.tier : null) ??
              fb.tier,
            label: typeof r.label === 'string' ? r.label : fb.label,
            priceMonthlyBrl:
              typeof r.price_monthly_brl === 'string'
                ? r.price_monthly_brl
                : fb.priceMonthlyBrl,
            watermark:
              typeof r.watermark === 'boolean' ? r.watermark : fb.watermark,
            imageLocked:
              typeof r.image_locked === 'boolean'
                ? r.image_locked
                : fb.imageLocked,
            allowExport:
              typeof r.allow_export === 'boolean'
                ? r.allow_export
                : fb.allowExport,
            allowPrint:
              typeof r.allow_print === 'boolean'
                ? r.allow_print
                : fb.allowPrint,
            allowAllStyles:
              typeof r.allow_all_styles === 'boolean'
                ? r.allow_all_styles
                : fb.allowAllStyles,
            allowHdExtract:
              typeof r.allow_hd_extract === 'boolean'
                ? r.allow_hd_extract
                : fb.allowHdExtract,
            dailyAiQuota:
              typeof r.daily_ai_quota === 'number'
                ? r.daily_ai_quota
                : fb.dailyAiQuota,
          };
        })
      : catalog;

  return {
    tier,
    entitlements: {
      tier,
      label:
        typeof entRaw.label === 'string' ? entRaw.label : fallbackEnt.label,
      priceMonthlyBrl:
        typeof entRaw.price_monthly_brl === 'string'
          ? entRaw.price_monthly_brl
          : fallbackEnt.priceMonthlyBrl,
      watermark:
        typeof entRaw.watermark === 'boolean'
          ? entRaw.watermark
          : fallbackEnt.watermark,
      imageLocked:
        typeof entRaw.image_locked === 'boolean'
          ? entRaw.image_locked
          : fallbackEnt.imageLocked,
      allowExport:
        typeof entRaw.allow_export === 'boolean'
          ? entRaw.allow_export
          : fallbackEnt.allowExport,
      allowPrint:
        typeof entRaw.allow_print === 'boolean'
          ? entRaw.allow_print
          : fallbackEnt.allowPrint,
      allowAllStyles:
        typeof entRaw.allow_all_styles === 'boolean'
          ? entRaw.allow_all_styles
          : fallbackEnt.allowAllStyles,
      allowHdExtract:
        typeof entRaw.allow_hd_extract === 'boolean'
          ? entRaw.allow_hd_extract
          : fallbackEnt.allowHdExtract,
      dailyAiQuota:
        typeof entRaw.daily_ai_quota === 'number'
          ? entRaw.daily_ai_quota
          : fallbackEnt.dailyAiQuota,
    },
    aiUsedToday:
      typeof data.ai_used_today === 'number' ? data.ai_used_today : 0,
    aiRemainingToday:
      typeof data.ai_remaining_today === 'number'
        ? data.ai_remaining_today
        : fallbackEnt.dailyAiQuota,
    plans,
    billingMode: parseBillingMode(data.billing_mode),
    subscriptionStatus: parseSubscriptionStatus(data.subscription_status),
    provider: typeof data.provider === 'string' ? data.provider : undefined,
    expiresAt: typeof data.expires_at === 'string' ? data.expires_at : null,
  };
}

function parseAlgorithmHeader(raw: string | null): StencilAlgorithm {
  if (
    raw === 'bw_realism' ||
    raw === 'color_realism' ||
    raw === 'stipple' ||
    raw === 'studio_line' ||
    raw === 'blackwork' ||
    raw === 'dotwork'
  ) {
    return raw;
  }
  return 'studio_line';
}

function parseSourceKindHeader(raw: string | null): SourceKind | undefined {
  if (raw === 'paper' || raw === 'flash' || raw === 'photo') {
    return raw;
  }
  return undefined;
}

function parseInkCoverageHeader(raw: string | null): number | undefined {
  if (!raw) return undefined;
  const val = Number(raw);
  if (Number.isFinite(val) && val >= 0 && val <= 100) {
    return val;
  }
  return undefined;
}

const MAX_UPLOAD_BYTES = 10 * 1024 * 1024; // 10 MB
const REQUEST_TIMEOUT_MS = 30_000;
const AI_EXTRACT_TIMEOUT_MS = 75_000;

const DEFAULT_API_BASE_URL =
  Platform.OS === 'android' ? 'http://10.0.2.2:8080' : 'http://localhost:8080';
const API_BASE_URL = process.env.EXPO_PUBLIC_API_URL ?? DEFAULT_API_BASE_URL;

export class StencilApiError extends Error {
  status?: number;

  constructor(message: string, status?: number) {
    super(message);
    this.name = 'StencilApiError';
    this.status = status;
  }
}

function buildJsonParamsBody(params: StencilParams): string {
  return JSON.stringify({
    threshold: params.threshold,
    invert: params.invert,
    width_mm: params.printerWidthMm,
    ...(params.mode !== undefined ? { mode: params.mode } : {}),
    ...(params.rotateDeg !== undefined ? { rotate_deg: params.rotateDeg } : {}),
    ...(params.removeBg !== undefined ? { remove_bg: params.removeBg } : {}),
    ...(params.scalePct !== undefined ? { scale_pct: params.scalePct } : {}),
    ...(params.strokeWidth !== undefined
      ? { stroke_width: params.strokeWidth }
      : {}),
    ...(params.crop !== undefined ? { crop: params.crop } : {}),
    ...(params.mirror !== undefined ? { mirror: params.mirror } : {}),
    ...(params.eraseStrokes && params.eraseStrokes.length > 0
      ? { erase_strokes: params.eraseStrokes }
      : {}),
  });
}

async function parseStencilResponse(
  response: Response,
  fallbackJobId: string,
  image: CapturedImage,
  params: StencilParams,
  startedAt: number
): Promise<StencilResult> {
  const jobId = response.headers?.get('X-Stencil-Job-Id') ?? fallbackJobId;
  const algorithm = parseAlgorithmHeader(
    response.headers?.get('X-Stencil-Algorithm') ?? null
  );
  const sourceKind = parseSourceKindHeader(
    response.headers?.get('X-Stencil-Source') ?? null
  );
  const inkCoveragePct = parseInkCoverageHeader(
    response.headers?.get('X-Stencil-Ink-Pct') ?? null
  );
  const aiExtracted =
    response.headers?.get('X-Stencil-AI-Extracted') === 'true';
  const hdExtracted = response.headers?.get('X-Stencil-HD') === 'true';
  const aiProvider =
    response.headers?.get('X-Stencil-AI-Provider')?.trim() || undefined;
  const tier = parsePlanTierHeader(
    response.headers?.get('X-Stencil-Tier') ?? null
  );
  const lockedHeader = response.headers?.get('X-Stencil-Locked');
  const locked =
    lockedHeader !== null && lockedHeader !== undefined
      ? lockedHeader === 'true'
      : undefined;

  const blob = await response.blob();
  const previewUri = await blobToDataUri(blob);
  const widthPx = params.printerWidthMm === 80 ? 576 : 384;
  const heightHeader = Number(response.headers?.get('X-Stencil-Height-Px'));
  const heightPx =
    Number.isFinite(heightHeader) && heightHeader > 0
      ? heightHeader
      : Math.round((image.height / Math.max(image.width, 1)) * widthPx);

  return {
    jobId,
    previewUri,
    widthPx,
    heightPx,
    processingMs: Date.now() - startedAt,
    algorithm,
    ...(sourceKind ? { sourceKind } : {}),
    ...(inkCoveragePct !== undefined ? { inkCoveragePct } : {}),
    ...(aiExtracted ? { aiExtracted: true } : {}),
    ...(hdExtracted ? { hdExtracted: true } : {}),
    ...(aiProvider ? { aiProvider } : {}),
    ...(tier ? { tier } : {}),
    ...(locked !== undefined ? { locked } : {}),
  };
}

/**
 * Validates image size before upload (max 10 MB per project guidelines).
 */
export function validateImageForUpload(image: CapturedImage): void {
  if (image.fileSize !== undefined && image.fileSize > MAX_UPLOAD_BYTES) {
    throw new StencilApiError(
      'A imagem excede o limite de 10 MB. Escolha uma foto menor ou reduza a resolução.'
    );
  }
}

/**
 * Sends the captured image as multipart/form-data to the Go Stencil Engine.
 * Falls back to local preview URI in dev mode when backend is unreachable.
 */
export async function generateStencil(
  image: CapturedImage,
  params: StencilParams
): Promise<StencilResult> {
  validateImageForUpload(image);

  const formData = new FormData();
  if (Platform.OS === 'web') {
    const fileRes = await fetch(image.uri);
    const fileBlob = await fileRes.blob();
    formData.append('image', fileBlob, 'art.jpg');
  } else {
    let appended = false;
    try {
      const expoFile = new ExpoFile(image.uri);
      if (expoFile && typeof expoFile === 'object' && 'bytes' in expoFile) {
        formData.append('image', expoFile as unknown as Blob);
        appended = true;
      }
    } catch {
      // Fallback for Jest / non-ExpoFile environments.
    }
    if (!appended) {
      formData.append('image', {
        uri: image.uri,
        name: 'art.jpg',
        type: image.mimeType ?? 'image/jpeg',
      } as unknown as Blob);
    }
  }
  formData.append('threshold', String(params.threshold));
  formData.append('invert', String(params.invert));
  formData.append('width_mm', String(params.printerWidthMm));
  if (params.mode) formData.append('mode', params.mode);
  if (params.rotateDeg !== undefined)
    formData.append('rotate_deg', String(params.rotateDeg));
  if (params.removeBg !== undefined)
    formData.append('remove_bg', String(params.removeBg));
  if (params.scalePct !== undefined)
    formData.append('scale_pct', String(params.scalePct));
  if (params.strokeWidth !== undefined)
    formData.append('stroke_width', String(params.strokeWidth));
  if (params.crop) formData.append('crop', JSON.stringify(params.crop));
  if (params.mirror !== undefined)
    formData.append('mirror', String(params.mirror));
  if (params.eraseStrokes && params.eraseStrokes.length > 0)
    formData.append('erase_strokes', JSON.stringify(params.eraseStrokes));

  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  const startedAt = Date.now();

  try {
    const response = await fetch(`${API_BASE_URL}/api/v1/stencil`, {
      method: 'POST',
      headers: buildClientHeaders(),
      body: formData,
      signal: controller.signal,
    });

    if (!response.ok) {
      const errorText = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        errorText || 'Não foi possível processar o decalque. Tente novamente.',
        response.status
      );
    }

    const fallbackJobId = `local-${Date.now()}`;
    return await parseStencilResponse(
      response,
      fallbackJobId,
      image,
      params,
      startedAt
    );
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    if (error instanceof Error && error.name === 'AbortError') {
      throw new StencilApiError(
        'O processamento demorou mais que o esperado. Tente novamente.'
      );
    }

    const detail = error instanceof Error ? error.message : String(error);
    throw new StencilApiError(
      `Sem conexão com o servidor de decalque (${API_BASE_URL}): ${detail}`
    );
  } finally {
    clearTimeout(timeoutId);
  }
}

/**
 * Reprocesses only stages 6-8 (binarization/inversion) on the backend using jobId
 * without re-uploading the original photo.
 */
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
      `${API_BASE_URL}/api/v1/stencil/${jobId}/reprocess`,
      {
        method: 'POST',
        headers: buildClientHeaders({
          'Content-Type': 'application/json',
        }),
        body: buildJsonParamsBody(params),
        signal: controller.signal,
      }
    );

    if (!response.ok) {
      const errorText = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        errorText || 'Erro ao ajustar o limiar do decalque.',
        response.status
      );
    }

    return await parseStencilResponse(
      response,
      jobId,
      image,
      params,
      startedAt
    );
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    throw new StencilApiError(
      `Não foi possível atualizar o preview (${API_BASE_URL}).`
    );
  } finally {
    clearTimeout(timeoutId);
  }
}

/**
 * Uses the backend hybrid LLM extractor once to isolate ONLY the tattoo ink
 * from curved skin/clothing onto pure white, returning a new cached jobId for
 * deterministic reprocessing.
 */
export async function extractTattooWithAI(
  jobId: string,
  image: CapturedImage,
  params: StencilParams
): Promise<StencilResult> {
  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), AI_EXTRACT_TIMEOUT_MS);
  const startedAt = Date.now();

  try {
    const response = await fetch(
      `${API_BASE_URL}/api/v1/stencil/${encodeURIComponent(jobId)}/extract-ai`,
      {
        method: 'POST',
        headers: buildClientHeaders({
          'Content-Type': 'application/json',
        }),
        body: buildJsonParamsBody(params),
        signal: controller.signal,
      }
    );

    if (!response.ok) {
      const errorText = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        errorText || 'Não foi possível extrair o desenho com IA.',
        response.status
      );
    }

    return await parseStencilResponse(
      response,
      jobId,
      image,
      params,
      startedAt
    );
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    if (error instanceof Error && error.name === 'AbortError') {
      throw new StencilApiError(
        'A extração com IA demorou mais que o esperado. Tente novamente.'
      );
    }
    const detail = error instanceof Error ? error.message : String(error);
    throw new StencilApiError(
      `Sem conexão para extração com IA (${API_BASE_URL}): ${detail}`
    );
  } finally {
    clearTimeout(timeoutId);
  }
}

function parseAuthUserPayload(raw: unknown): AuthUser {
  const data = (raw ?? {}) as Record<string, unknown>;
  const id = typeof data.id === 'string' ? data.id : '';
  const name = typeof data.name === 'string' ? data.name : '';
  const email = typeof data.email === 'string' ? data.email : '';
  const createdAt =
    typeof data.created_at === 'string' ? data.created_at : undefined;
  if (!id || !email) {
    throw new StencilApiError('Resposta de usuário inválida do servidor.');
  }
  return {
    id,
    name: name || email,
    email,
    ...(createdAt ? { createdAt } : {}),
  };
}

export async function registerAccount(input: {
  name: string;
  email: string;
  password: string;
}): Promise<{ token: string; user: AuthUser; plan: PlanStatus }> {
  try {
    const response = await fetch(`${API_BASE_URL}/api/v1/auth/register`, {
      method: 'POST',
      headers: buildClientHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify(input),
    });
    if (!response.ok) {
      const msg = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        msg || 'Não foi possível criar a conta.',
        response.status
      );
    }
    const raw = (await response.json()) as Record<string, unknown>;
    const token = typeof raw.token === 'string' ? raw.token : '';
    if (!token) {
      throw new StencilApiError('Token de sessão não retornado.');
    }
    return {
      token,
      user: parseAuthUserPayload(raw.user),
      plan: parsePlanStatusPayload(raw.plan),
    };
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    throw new StencilApiError(
      `Sem conexão para criar conta (${API_BASE_URL}).`
    );
  }
}

export async function loginAccount(input: {
  email: string;
  password: string;
}): Promise<{ token: string; user: AuthUser; plan: PlanStatus }> {
  try {
    const response = await fetch(`${API_BASE_URL}/api/v1/auth/login`, {
      method: 'POST',
      headers: buildClientHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify(input),
    });
    if (!response.ok) {
      const msg = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        msg || 'E-mail ou senha incorretos.',
        response.status
      );
    }
    const raw = (await response.json()) as Record<string, unknown>;
    const token = typeof raw.token === 'string' ? raw.token : '';
    if (!token) {
      throw new StencilApiError('Token de sessão não retornado.');
    }
    return {
      token,
      user: parseAuthUserPayload(raw.user),
      plan: parsePlanStatusPayload(raw.plan),
    };
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    throw new StencilApiError(`Sem conexão para login (${API_BASE_URL}).`);
  }
}

export async function fetchMe(): Promise<{
  token?: string;
  user: AuthUser;
  plan: PlanStatus;
}> {
  const response = await fetch(`${API_BASE_URL}/api/v1/auth/me`, {
    method: 'GET',
    headers: buildClientHeaders(),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Sessão expirada. Faça login novamente.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  const freshToken =
    typeof raw.token === 'string' && raw.token.length > 0
      ? raw.token
      : undefined;
  return {
    ...(freshToken ? { token: freshToken } : {}),
    user: parseAuthUserPayload(raw.user),
    plan: parsePlanStatusPayload(raw.plan),
  };
}

export async function fetchPlan(): Promise<PlanStatus> {
  try {
    const response = await fetch(`${API_BASE_URL}/api/v1/plan`, {
      method: 'GET',
      headers: buildClientHeaders(),
    });
    if (!response.ok) {
      return DEFAULT_DEMO_PLAN;
    }
    const raw = (await response.json()) as unknown;
    return parsePlanStatusPayload(raw);
  } catch {
    return DEFAULT_DEMO_PLAN;
  }
}

export async function subscribePlan(tier: PlanTier): Promise<PlanStatus> {
  try {
    const response = await fetch(`${API_BASE_URL}/api/v1/plan/subscribe`, {
      method: 'POST',
      headers: buildClientHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ tier }),
    });
    if (!response.ok) {
      const msg = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        msg || 'Não foi possível atualizar a assinatura.',
        response.status
      );
    }
    const raw = (await response.json()) as unknown;
    return parsePlanStatusPayload(raw);
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    throw new StencilApiError(
      `Sem conexão para atualizar o plano (${API_BASE_URL}).`
    );
  }
}

export async function syncBilling(): Promise<PlanStatus> {
  try {
    const response = await fetch(`${API_BASE_URL}/api/v1/billing/sync`, {
      method: 'POST',
      headers: buildClientHeaders({ 'Content-Type': 'application/json' }),
    });
    if (!response.ok) {
      const msg = (await response.text().catch(() => '')).trim();
      throw new StencilApiError(
        msg || 'Não foi possível sincronizar sua assinatura.',
        response.status
      );
    }
    const raw = (await response.json()) as unknown;
    return parsePlanStatusPayload(raw);
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    throw new StencilApiError(
      `Sem conexão para sincronizar compras (${API_BASE_URL}).`
    );
  }
}

export async function logoutAccount(): Promise<void> {
  if (!authToken) return;
  try {
    await fetch(`${API_BASE_URL}/api/v1/auth/logout`, {
      method: 'POST',
      headers: buildClientHeaders(),
    });
  } catch {
    // Best-effort server token revocation; local session is always cleared.
  }
}

export async function deleteAccount(): Promise<void> {
  const response = await fetch(`${API_BASE_URL}/api/v1/auth/me`, {
    method: 'DELETE',
    headers: buildClientHeaders(),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível excluir a conta.',
      response.status
    );
  }
}

function blobToDataUri(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onloadend = () => {
      if (typeof reader.result === 'string') {
        resolve(reader.result);
      } else {
        reject(new StencilApiError('Falha ao ler imagem processada.'));
      }
    };
    reader.onerror = () =>
      reject(new StencilApiError('Falha ao ler imagem processada.'));
    reader.readAsDataURL(blob);
  });
}
