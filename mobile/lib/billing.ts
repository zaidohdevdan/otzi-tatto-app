import { Platform } from 'react-native';
import { StencilApiError, subscribePlan, syncBilling } from './stencilApi';
import { BillingMode, PlanStatus, PlanTier } from './types';

export interface PurchasesPackage {
  identifier: string;
  product?: {
    identifier: string;
  };
  packageType?: string;
}

export interface PurchasesOffering {
  identifier: string;
  availablePackages: PurchasesPackage[];
}

export interface PurchasesCustomerInfo {
  activeSubscriptions?: string[];
  entitlements?: {
    active?: Record<string, unknown>;
  };
}

export interface PurchasesSDK {
  configure(options: {
    apiKey: string;
    appUserID?: string;
  }): void | Promise<void>;
  logIn?(appUserID: string): Promise<unknown>;
  logOut?(): Promise<unknown>;
  getOfferings(): Promise<{ current: PurchasesOffering | null }>;
  purchasePackage(
    pkg: PurchasesPackage
  ): Promise<{ customerInfo: PurchasesCustomerInfo }>;
  restorePurchases(): Promise<PurchasesCustomerInfo>;
}

export type PurchaseResult =
  { status: 'purchased'; plan: PlanStatus } | { status: 'cancelled' };

type PurchasesLoader = () => Promise<PurchasesSDK | null>;

let configuredSDK: PurchasesSDK | null = null;
let configuredKey = '';
let configuredUserId: string | null = null;

async function defaultPurchasesLoader(): Promise<PurchasesSDK | null> {
  if (Platform.OS !== 'ios' && Platform.OS !== 'android') {
    return null;
  }
  const globalHook = (globalThis as { __OTZI_PURCHASES_SDK__?: PurchasesSDK })
    .__OTZI_PURCHASES_SDK__;
  if (globalHook) {
    return globalHook;
  }
  try {
    const pkgName = 'react-native-purchases';
    const mod = (await import(pkgName)) as {
      default?: PurchasesSDK;
    } & Partial<PurchasesSDK>;
    const candidate = mod.default ?? (mod as PurchasesSDK);
    if (candidate && typeof candidate.configure === 'function') {
      return candidate;
    }
    return null;
  } catch {
    return null;
  }
}

let sdkLoader: PurchasesLoader = defaultPurchasesLoader;

export function setPurchasesLoaderForTesting(loader?: PurchasesLoader): void {
  sdkLoader = loader ?? defaultPurchasesLoader;
  configuredSDK = null;
  configuredKey = '';
  configuredUserId = null;
}

function getRevenueCatApiKey(): string {
  if (Platform.OS === 'ios') {
    return (process.env.EXPO_PUBLIC_REVENUECAT_IOS_KEY ?? '').trim();
  }
  if (Platform.OS === 'android') {
    return (process.env.EXPO_PUBLIC_REVENUECAT_ANDROID_KEY ?? '').trim();
  }
  return '';
}

function isPurchaseCancelledError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false;
  const e = err as { userCancelled?: unknown; code?: unknown };
  if (e.userCancelled === true) return true;
  if (e.code === 'PURCHASE_CANCELLED' || e.code === '1') return true;
  return false;
}

function findPackageForTier(
  offering: PurchasesOffering | null,
  tier: 'plus' | 'pro'
): PurchasesPackage | null {
  if (!offering || !Array.isArray(offering.availablePackages)) {
    return null;
  }
  return (
    offering.availablePackages.find((pkg) => {
      const id = pkg.identifier?.toLowerCase() ?? '';
      const prodId = pkg.product?.identifier?.toLowerCase() ?? '';
      return id.includes(tier) || prodId.includes(tier);
    }) ?? null
  );
}

export async function initBilling(userId: string | null): Promise<boolean> {
  const apiKey = getRevenueCatApiKey();
  if (!apiKey) {
    return false;
  }
  const sdk = await sdkLoader();
  if (!sdk) {
    return false;
  }
  if (!configuredSDK || configuredKey !== apiKey) {
    await sdk.configure({
      apiKey,
      appUserID: userId ?? undefined,
    });
    configuredSDK = sdk;
    configuredKey = apiKey;
    configuredUserId = userId;
    return true;
  }
  if (userId && userId !== configuredUserId && sdk.logIn) {
    await sdk.logIn(userId);
    configuredUserId = userId;
  }
  return true;
}

export async function logoutBilling(): Promise<void> {
  if (configuredSDK?.logOut) {
    try {
      await configuredSDK.logOut();
    } catch {
      // Best-effort RevenueCat logout on client sign-out.
    }
  }
  configuredUserId = null;
}

export async function purchasePlan(
  tier: PlanTier,
  billingMode?: BillingMode,
  userId?: string | null
): Promise<PurchaseResult> {
  if (tier === 'demo' || billingMode !== 'revenuecat') {
    const plan = await subscribePlan(tier);
    return { status: 'purchased', plan };
  }

  const initialized = await initBilling(userId ?? configuredUserId);
  if (!initialized || !configuredSDK) {
    throw new StencilApiError(
      'Compras na loja exigem a versão oficial do aplicativo (App Store / Google Play) com chave RevenueCat configurada.'
    );
  }

  const offerings = await configuredSDK.getOfferings();
  const targetPkg = findPackageForTier(offerings.current, tier);
  if (!targetPkg) {
    throw new StencilApiError(
      `Pacote de assinatura "${tier.toUpperCase()}" não encontrado na loja.`
    );
  }

  try {
    await configuredSDK.purchasePackage(targetPkg);
  } catch (err: unknown) {
    if (isPurchaseCancelledError(err)) {
      return { status: 'cancelled' };
    }
    throw err instanceof StencilApiError
      ? err
      : new StencilApiError('Não foi possível concluir o pagamento na loja.');
  }

  const syncedPlan = await syncBilling();
  return { status: 'purchased', plan: syncedPlan };
}

export async function restorePurchases(
  userId?: string | null
): Promise<PlanStatus> {
  const initialized = await initBilling(userId ?? configuredUserId);
  if (initialized && configuredSDK) {
    await configuredSDK.restorePurchases();
  }
  return syncBilling();
}
