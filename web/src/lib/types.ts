export type AppRoute = 'home' | 'studio';

export interface AuthUser {
  id: string;
  name: string;
  email: string;
  createdAt?: string;
}

export type PlanTier = 'demo' | 'plus' | 'pro';

export type BillingMode = 'mock' | 'revenuecat' | 'mercadopago';

export type SubscriptionStatus =
  'active' | 'canceled' | 'expired' | 'billing_issue';

export type QuotaWindow = 'lifetime' | 'monthly';

export interface PlanEntitlements {
  tier: PlanTier;
  label: string;
  priceMonthlyBrl: string;
  watermark: boolean;
  imageLocked: boolean;
  allowExport: boolean;
  allowAllStyles: boolean;
  allowHdExtract: boolean;
  dailyAiQuota: number;
  monthlyAiQuota?: number;
  quotaWindow?: QuotaWindow;
}

export interface PlanStatus {
  tier: PlanTier;
  entitlements: PlanEntitlements;
  aiUsedToday: number;
  aiRemainingToday: number;
  aiUsedPeriod?: number;
  aiRemainingPeriod?: number;
  quotaWindow?: QuotaWindow;
  plans: PlanEntitlements[];
  billingMode?: BillingMode;
  subscriptionStatus?: SubscriptionStatus;
  provider?: string;
  expiresAt?: string | null;
}

export type StencilMode =
  | 'original'
  | 'bw_realism'
  | 'color_realism'
  | 'stipple'
  | 'studio_line'
  | 'shading_map'
  | 'blackwork'
  | 'dotwork';

export type StencilAlgorithm = StencilMode;

export type RotateDeg = 0 | 90 | 180 | 270;

export type StrokeWidth = 0 | 1 | 2;

export type SourceKind = 'paper' | 'flash' | 'photo';

export type CanvasSurface = 'paper' | 'carbon' | 'darkroom';

export interface CropRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface ErasePoint {
  x: number;
  y: number;
}

export interface EraseStroke {
  radius: number;
  points: ErasePoint[];
}

export interface CapturedImage {
  file: File;
  previewUrl: string;
  width: number;
  height: number;
  fileSize: number;
  mimeType: string;
}

export interface StencilParams {
  threshold: number;
  invert: boolean;
  mode: StencilMode;
  rotateDeg: RotateDeg;
  removeBg: boolean;
  scalePct: number;
  strokeWidth: StrokeWidth;
  crop: CropRect | null;
  mirror: boolean;
  eraseStrokes: EraseStroke[];
}

export interface StencilResult {
  jobId: string;
  previewUrl: string;
  blob: Blob;
  widthPx: number;
  heightPx: number;
  processingMs: number;
  algorithm: StencilAlgorithm;
  sourceKind?: SourceKind;
  inkCoveragePct?: number;
  aiExtracted?: boolean;
  bgRemoved?: boolean;
  hdExtracted?: boolean;
  aiProvider?: string;
  aiFallback?: boolean;
  tier?: PlanTier;
  locked?: boolean;
}
