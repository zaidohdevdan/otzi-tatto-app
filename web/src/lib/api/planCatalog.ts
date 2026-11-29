import {
  BillingMode,
  PlanEntitlements,
  PlanStatus,
  PlanTier,
  SubscriptionStatus,
} from '../types';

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

export function parsePlanTier(
  raw: string | null | undefined
): PlanTier | undefined {
  if (raw === 'demo' || raw === 'plus' || raw === 'pro') return raw;
  return undefined;
}

export function parseBillingMode(raw: unknown): BillingMode | undefined {
  if (raw === 'mock' || raw === 'revenuecat' || raw === 'mercadopago') {
    return raw;
  }
  return undefined;
}

export function parseSubscriptionStatus(
  raw: unknown
): SubscriptionStatus | undefined {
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

export function parsePlanStatusPayload(raw: unknown): PlanStatus {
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
