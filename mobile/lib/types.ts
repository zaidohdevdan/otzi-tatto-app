export type AppRoute = 'home' | 'preview' | 'print';

export type PrinterWidthMm = 58 | 80;

export interface CapturedImage {
  uri: string;
  width: number;
  height: number;
  fileSize?: number;
  mimeType?: string;
}

export interface StencilParams {
  /** Threshold offset or value (-50 to +50 around Otsu/Sauvola, or 0-255). */
  threshold: number;
  /** Invert black/white pixels. */
  invert: boolean;
  /** Printer paper width in mm (58mm = 384px, 80mm = 576px). */
  printerWidthMm: PrinterWidthMm;
}

export interface StencilResult {
  jobId: string;
  previewUri: string;
  widthPx: number;
  heightPx: number;
  processingMs: number;
  algorithm: 'otsu' | 'sauvola';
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
