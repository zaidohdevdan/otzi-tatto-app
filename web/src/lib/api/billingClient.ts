import { BillingMode, PlanStatus, PlanTier } from '../types';
import { API_BASE, StencilApiError, buildHeaders } from './httpClient';
import {
  DEFAULT_DEMO_PLAN,
  parseBillingMode,
  parsePlanStatusPayload,
  parsePlanTier,
} from './planCatalog';

export interface BillingCheckoutSession {
  provider: BillingMode;
  checkoutUrl: string;
  preferenceId: string;
  tier: PlanTier;
  amountBrl: number;
  sandbox: boolean;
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
