export type AppRoute = 'home' | 'preview' | 'print' | 'paywall' | 'auth';

export interface AuthUser {
  id: string;
  name: string;
  email: string;
  createdAt?: string;
}

export interface AuthSession {
  token: string;
  user: AuthUser;
}

export type PlanTier = 'demo' | 'plus' | 'pro';

export type BillingMode = 'mock' | 'revenuecat';

export type SubscriptionStatus =
  'active' | 'canceled' | 'expired' | 'billing_issue';

export interface PlanEntitlements {
  tier: PlanTier;
  label: string;
  priceMonthlyBrl: string;
  watermark: boolean;
  imageLocked: boolean;
  allowExport: boolean;
  allowPrint: boolean;
  allowAllStyles: boolean;
  allowHdExtract: boolean;
  dailyAiQuota: number;
}

export interface PlanStatus {
  tier: PlanTier;
  entitlements: PlanEntitlements;
  aiUsedToday: number;
  aiRemainingToday: number;
  plans: PlanEntitlements[];
  billingMode?: BillingMode;
  subscriptionStatus?: SubscriptionStatus;
  provider?: string;
  expiresAt?: string | null;
}

export type PrinterWidthMm = 58 | 80;

export type StencilMode =
  | 'bw_realism'
  | 'color_realism'
  | 'stipple'
  | 'studio_line'
  | 'blackwork'
  | 'dotwork';

export type StencilAlgorithm =
  | 'bw_realism'
  | 'color_realism'
  | 'stipple'
  | 'studio_line'
  | 'blackwork'
  | 'dotwork';

export type RotateDeg = 0 | 90 | 180 | 270;

export type StrokeWidth = 0 | 1 | 2;

export type SourceKind = 'paper' | 'flash' | 'photo';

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
  /** Normalized brush radius relative to stencil width (0..0.25). */
  radius: number;
  /** Polyline of normalized [0..1] image coordinates. */
  points: ErasePoint[];
}

export interface CapturedImage {
  uri: string;
  width: number;
  height: number;
  fileSize?: number;
  mimeType?: string;
}

export interface StencilParams {
  /** Refinement intensity / tonal offset (-50 to +50). */
  threshold: number;
  /** Invert black/white tones. */
  invert: boolean;
  /** Printer paper width in mm (58mm = 384px, 80mm = 576px). */
  printerWidthMm: PrinterWidthMm;
  /** Studio refinement style. */
  mode?: StencilMode;
  /** Clockwise rotation in degrees. */
  rotateDeg?: RotateDeg;
  /** Remove border-connected background deterministically. */
  removeBg?: boolean;
  /** Scale artwork within thermal paper width (50..100). */
  scalePct?: number;
  /** Ink stroke dilation radius (0, 1, 2 px). */
  strokeWidth?: StrokeWidth;
  /** Normalized [0..1] crop region. */
  crop?: CropRect | null;
  /** Flip stencil horizontally. */
  mirror?: boolean;
  /** Freehand eraser strokes painted on top of the processed stencil. */
  eraseStrokes?: EraseStroke[];
}

export interface StencilResult {
  jobId: string;
  previewUri: string;
  widthPx: number;
  heightPx: number;
  processingMs: number;
  algorithm: StencilAlgorithm;
  sourceKind?: SourceKind;
  inkCoveragePct?: number;
  aiExtracted?: boolean;
  hdExtracted?: boolean;
  aiProvider?: string;
  tier?: PlanTier;
  locked?: boolean;
}

export interface BluetoothPrinter {
  id: string;
  name: string;
  address: string;
  lastUsed?: boolean;
}

export type PrintState =
  | { status: 'idle' }
  | { status: 'connecting'; printerName: string }
  | { status: 'printing'; progress: number; printerName: string }
  | { status: 'success'; printerName: string }
  | { status: 'error'; code: PrintErrorCode; message: string };

export type PrintErrorCode =
  | 'PERMISSION_DENIED'
  | 'BLUETOOTH_OFF'
  | 'PRINTER_DISCONNECTED'
  | 'OUT_OF_PAPER'
  | 'PRINT_INTERRUPTED'
  | 'UNKNOWN';
