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

const MAX_UPLOAD_BYTES = 10 * 1024 * 1024;
const REQUEST_TIMEOUT_MS = 30_000;
const AI_EXTRACT_TIMEOUT_MS = 75_000;
const API_BASE = (import.meta.env.VITE_API_URL ?? '').replace(/\/$/, '');

let anonClientId = '';

function getClientId(): string {
  if (!anonClientId) {
    const rand =
      typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
        ? crypto.randomUUID().replace(/-/g, '').slice(0, 12)
        : Math.random().toString(36).slice(2, 14);
    anonClientId = `web_${rand}`;
  }
  return anonClientId;
}

function readCsrfToken(): string | null {
  if (typeof document === 'undefined') return null;
  const cookies = document.cookie ? document.cookie.split('; ') : [];
  for (const entry of cookies) {
    const eq = entry.indexOf('=');
    if (eq <= 0) continue;
    const name = entry.slice(0, eq).trim();
    if (name === 'otzi_csrf') {
      return decodeURIComponent(entry.slice(eq + 1));
    }
  }
  return null;
}

function buildHeaders(
  extra?: Record<string, string>,
  includeCsrf = false
): Record<string, string> {
  const csrf = includeCsrf ? readCsrfToken() : null;
  return {
    ...extra,
    'X-Otzi-Client-Id': getClientId(),
    ...(csrf ? { 'X-CSRF-Token': csrf } : {}),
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
      allowAllStyles: true,
      allowHdExtract: false,
      dailyAiQuota: 2,
      monthlyAiQuota: 2,
      quotaWindow: 'lifetime',
    },
    {
      tier: 'plus',
      label: 'Plus',
      priceMonthlyBrl: 'R$ 29,90/mês',
      watermark: false,
      imageLocked: false,
      allowExport: true,
      allowAllStyles: true,
      allowHdExtract: false,
      dailyAiQuota: 8,
      monthlyAiQuota: 60,
      quotaWindow: 'monthly',
    },
    {
      tier: 'pro',
      label: 'Pro',
      priceMonthlyBrl: 'R$ 59,90/mês',
      watermark: false,
      imageLocked: false,
      allowExport: true,
      allowAllStyles: true,
      allowHdExtract: true,
      dailyAiQuota: 20,
      monthlyAiQuota: 180,
      quotaWindow: 'monthly',
    },
  ];
}

export const DEFAULT_DEMO_PLAN: PlanStatus = {
  tier: 'demo',
  entitlements: buildPlanCatalog()[0],
  aiUsedToday: 0,
  aiRemainingToday: 2,
  aiUsedPeriod: 0,
  aiRemainingPeriod: 2,
  quotaWindow: 'lifetime',
  plans: buildPlanCatalog(),
};

function parsePlanTier(raw: string | null | undefined): PlanTier | undefined {
  if (raw === 'demo' || raw === 'plus' || raw === 'pro') return raw;
  return undefined;
}

function parseBillingMode(raw: unknown): BillingMode | undefined {
  if (raw === 'mock' || raw === 'revenuecat' || raw === 'mercadopago') {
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
    parsePlanTier(typeof data.tier === 'string' ? data.tier : null) ?? 'demo';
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
              parsePlanTier(typeof r.tier === 'string' ? r.tier : null) ??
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
            monthlyAiQuota:
              typeof r.monthly_ai_quota === 'number'
                ? r.monthly_ai_quota
                : fb.monthlyAiQuota,
            quotaWindow:
              r.quota_window === 'lifetime' || r.quota_window === 'monthly'
                ? r.quota_window
                : fb.quotaWindow,
          };
        })
      : catalog;

  const parsedPeriodQuota =
    typeof entRaw.monthly_ai_quota === 'number'
      ? entRaw.monthly_ai_quota
      : fallbackEnt.monthlyAiQuota;
  const parsedWindow =
    data.quota_window === 'lifetime' || data.quota_window === 'monthly'
      ? data.quota_window
      : entRaw.quota_window === 'lifetime' || entRaw.quota_window === 'monthly'
        ? entRaw.quota_window
        : fallbackEnt.quotaWindow;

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
      monthlyAiQuota: parsedPeriodQuota,
      quotaWindow: parsedWindow,
    },
    aiUsedToday:
      typeof data.ai_used_today === 'number' ? data.ai_used_today : 0,
    aiRemainingToday:
      typeof data.ai_remaining_today === 'number'
        ? data.ai_remaining_today
        : fallbackEnt.dailyAiQuota,
    aiUsedPeriod:
      typeof data.ai_used_period === 'number'
        ? data.ai_used_period
        : typeof data.ai_used_today === 'number'
          ? data.ai_used_today
          : 0,
    aiRemainingPeriod:
      typeof data.ai_remaining_period === 'number'
        ? data.ai_remaining_period
        : (parsedPeriodQuota ?? fallbackEnt.dailyAiQuota),
    quotaWindow: parsedWindow,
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

export class StencilApiError extends Error {
  status?: number;

  constructor(message: string, status?: number) {
    super(message);
    this.name = 'StencilApiError';
    this.status = status;
  }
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

function parseAuthUserPayload(raw: unknown): AuthUser {
  const data = (raw ?? {}) as Record<string, unknown>;
  return {
    id: typeof data.id === 'string' ? data.id : '',
    name: typeof data.name === 'string' ? data.name : '',
    email: typeof data.email === 'string' ? data.email : '',
    createdAt:
      typeof data.created_at === 'string' ? data.created_at : undefined,
  };
}

export async function registerAccount(input: {
  name: string;
  email: string;
  password: string;
}): Promise<{ user: AuthUser; plan: PlanStatus }> {
  const response = await fetch(`${API_BASE}/api/v1/auth/register`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: JSON.stringify(input),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível concluir o cadastro.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return {
    user: parseAuthUserPayload(raw.user),
    plan: parsePlanStatusPayload(raw.plan),
  };
}

export async function loginAccount(input: {
  email: string;
  password: string;
}): Promise<{ user: AuthUser; plan: PlanStatus }> {
  const response = await fetch(`${API_BASE}/api/v1/auth/login`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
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
  return {
    user: parseAuthUserPayload(raw.user),
    plan: parsePlanStatusPayload(raw.plan),
  };
}

export function hasSessionCookie(): boolean {
  return readCsrfToken() !== null;
}

export async function fetchMe(options?: { force?: boolean }): Promise<{
  user: AuthUser;
  plan: PlanStatus;
} | null> {
  if (!options?.force && !hasSessionCookie()) {
    return null;
  }
  const response = await fetch(`${API_BASE}/api/v1/auth/me`, {
    method: 'GET',
    credentials: 'include',
    headers: buildHeaders(),
  });
  if (response.status === 401) {
    return null;
  }
  if (!response.ok) {
    throw new StencilApiError(
      'Não foi possível validar sua sessão.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return {
    user: parseAuthUserPayload(raw.user),
    plan: parsePlanStatusPayload(raw.plan),
  };
}

export async function fetchPlan(): Promise<PlanStatus> {
  try {
    const response = await fetch(`${API_BASE}/api/v1/plan`, {
      method: 'GET',
      credentials: 'include',
      headers: buildHeaders(),
    });
    if (!response.ok) return DEFAULT_DEMO_PLAN;
    const raw = (await response.json()) as unknown;
    return parsePlanStatusPayload(raw);
  } catch {
    return DEFAULT_DEMO_PLAN;
  }
}

export async function subscribePlan(tier: PlanTier): Promise<PlanStatus> {
  const response = await fetch(`${API_BASE}/api/v1/plan/subscribe`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }, true),
    body: JSON.stringify({ tier }),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível atualizar a assinatura.',
      response.status
    );
  }
  return parsePlanStatusPayload(await response.json());
}

export interface BillingCheckoutSession {
  provider: BillingMode;
  checkoutUrl: string;
  preferenceId: string;
  tier: PlanTier;
  amountBrl: number;
  sandbox: boolean;
}

export async function createBillingCheckout(
  tier: Exclude<PlanTier, 'demo'>
): Promise<BillingCheckoutSession> {
  const response = await fetch(`${API_BASE}/api/v1/billing/checkout`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }, true),
    body: JSON.stringify({ tier }),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível gerar o link de pagamento.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  const checkoutUrl =
    typeof raw.checkout_url === 'string' ? raw.checkout_url.trim() : '';
  if (!checkoutUrl.startsWith('https://')) {
    throw new StencilApiError(
      'Link de pagamento inválido retornado pelo servidor.'
    );
  }
  return {
    provider: parseBillingMode(raw.provider) ?? 'mercadopago',
    checkoutUrl,
    preferenceId:
      typeof raw.preference_id === 'string' ? raw.preference_id : '',
    tier:
      parsePlanTier(typeof raw.tier === 'string' ? raw.tier : undefined) ??
      tier,
    amountBrl: typeof raw.amount_brl === 'number' ? raw.amount_brl : 0,
    sandbox: Boolean(raw.sandbox),
  };
}

export async function syncBilling(): Promise<PlanStatus> {
  const response = await fetch(`${API_BASE}/api/v1/billing/sync`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }, true),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível verificar sua assinatura agora.',
      response.status
    );
  }
  return parsePlanStatusPayload(await response.json());
}

export async function logoutAccount(): Promise<void> {
  await fetch(`${API_BASE}/api/v1/auth/logout`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders(undefined, true),
  }).catch(() => undefined);
}

export async function requestPasswordReset(email: string): Promise<string> {
  const response = await fetch(`${API_BASE}/api/v1/auth/forgot-password`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: JSON.stringify({ email }),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível solicitar a recuperação de senha.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return typeof raw.message === 'string' && raw.message
    ? raw.message
    : 'Se existir uma conta com este e-mail, enviaremos um link de recuperação válido por 30 minutos.';
}

export async function confirmPasswordReset(
  token: string,
  newPassword: string
): Promise<string> {
  const response = await fetch(`${API_BASE}/api/v1/auth/reset-password`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: JSON.stringify({ token, new_password: newPassword }),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Link de recuperação inválido ou expirado.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return typeof raw.message === 'string' && raw.message
    ? raw.message
    : 'Senha redefinida com sucesso. Faça login com sua nova senha.';
}

export async function deleteAccount(): Promise<void> {
  const response = await fetch(`${API_BASE}/api/v1/auth/me`, {
    method: 'DELETE',
    credentials: 'include',
    headers: buildHeaders(undefined, true),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível excluir a conta.',
      response.status
    );
  }
}
