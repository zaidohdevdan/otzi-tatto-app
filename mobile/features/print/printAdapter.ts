import { PermissionsAndroid, Platform } from 'react-native';
import { BluetoothPrinter, PrintErrorCode } from '@/lib/types';

export class PrintAdapterError extends Error {
  readonly code: PrintErrorCode;

  constructor(code: PrintErrorCode, message: string) {
    super(message);
    this.name = 'PrintAdapterError';
    this.code = code;
  }
}

interface EscPosBluetoothManager {
  isBluetoothEnabled?: () => Promise<boolean>;
  scanDevices?: () => Promise<string>;
  connect?: (address: string) => Promise<void>;
}

interface EscPosPrinterModule {
  printPic?: (
    base64: string,
    options: { width: number; left: number }
  ) => Promise<void>;
  printText?: (text: string, options: Record<string, unknown>) => Promise<void>;
}

interface EscPosNativeBridge {
  BluetoothManager?: EscPosBluetoothManager;
  BluetoothEscposPrinter?: EscPosPrinterModule;
}

let lastUsedPrinter: BluetoothPrinter | null = null;

function getNativeBridge(): EscPosNativeBridge | null {
  try {
    // Loaded lazily so Expo Go / web environments do not crash when native module is absent.
    // eslint-disable-next-line @typescript-eslint/no-require-imports
    return require('react-native-bluetooth-escpos-printer') as EscPosNativeBridge;
  } catch {
    return null;
  }
}

/**
 * Requests Android 12+ Bluetooth permissions (BLUETOOTH_SCAN & BLUETOOTH_CONNECT).
 */
export async function ensureBluetoothPermissions(): Promise<void> {
  if (Platform.OS !== 'android') {
    return;
  }

  const apiLevel = typeof Platform.Version === 'number' ? Platform.Version : 0;
  if (apiLevel >= 31) {
    const results = await PermissionsAndroid.requestMultiple([
      PermissionsAndroid.PERMISSIONS.BLUETOOTH_SCAN,
      PermissionsAndroid.PERMISSIONS.BLUETOOTH_CONNECT,
    ]);

    const scanGranted =
      results[PermissionsAndroid.PERMISSIONS.BLUETOOTH_SCAN] ===
      PermissionsAndroid.RESULTS.GRANTED;
    const connectGranted =
      results[PermissionsAndroid.PERMISSIONS.BLUETOOTH_CONNECT] ===
      PermissionsAndroid.RESULTS.GRANTED;

    if (!scanGranted || !connectGranted) {
      throw new PrintAdapterError(
        'PERMISSION_DENIED',
        'Permissão de Bluetooth negada. Libere Dispositivos Próximos nas configurações.'
      );
    }
  }
}

export function getLastUsedPrinter(): BluetoothPrinter | null {
  return lastUsedPrinter;
}

export async function listPairedPrinters(): Promise<BluetoothPrinter[]> {
  await ensureBluetoothPermissions();

  const bridge = getNativeBridge();
  if (!bridge?.BluetoothManager?.scanDevices) {
    if (__DEV__) {
      return [
        {
          id: 'dev-58mm',
          name: 'Térmica 58mm (Simulador)',
          address: '00:11:22:33:44:55',
          lastUsed: lastUsedPrinter?.address === '00:11:22:33:44:55',
        },
      ];
    }
    throw new PrintAdapterError(
      'PRINTER_DISCONNECTED',
      'Módulo Bluetooth ESC/POS indisponível. Use o Development Build.'
    );
  }

  const enabled = await bridge.BluetoothManager.isBluetoothEnabled?.();
  if (enabled === false) {
    throw new PrintAdapterError(
      'BLUETOOTH_OFF',
      'Bluetooth desligado. Ative o Bluetooth para localizar a impressora.'
    );
  }

  const raw = await bridge.BluetoothManager.scanDevices();
  const parsed = JSON.parse(raw) as {
    paired?: Array<{ name?: string; address: string }>;
  };

  const paired = parsed.paired ?? [];
  return paired.map((device) => ({
    id: device.address,
    name: device.name || 'Impressora Térmica',
    address: device.address,
    lastUsed: lastUsedPrinter?.address === device.address,
  }));
}

export async function printStencilRaster(
  printer: BluetoothPrinter,
  previewUri: string,
  widthPx: number,
  onProgress: (progress: number) => void
): Promise<void> {
  await ensureBluetoothPermissions();
  lastUsedPrinter = { ...printer, lastUsed: true };

  const bridge = getNativeBridge();
  if (
    !bridge?.BluetoothManager?.connect ||
    !bridge.BluetoothEscposPrinter?.printPic
  ) {
    if (__DEV__) {
      onProgress(35);
      await delay(350);
      onProgress(80);
      await delay(350);
      onProgress(100);
      return;
    }
    throw new PrintAdapterError(
      'PRINTER_DISCONNECTED',
      'Módulo de impressão Bluetooth não encontrado.'
    );
  }

  try {
    onProgress(20);
    await bridge.BluetoothManager.connect(printer.address);
    onProgress(55);

    const base64Data = previewUri.includes('base64,')
      ? previewUri.split('base64,')[1]
      : previewUri;

    await bridge.BluetoothEscposPrinter.printPic(base64Data, {
      width: widthPx,
      left: 0,
    });
    onProgress(100);
  } catch (err: unknown) {
    const message = err instanceof Error ? err.message.toLowerCase() : '';
    if (message.includes('paper')) {
      throw new PrintAdapterError(
        'OUT_OF_PAPER',
        'Papel da impressora acabou. Recarregue a bobina e tente novamente.'
      );
    }
    if (message.includes('connect') || message.includes('socket')) {
      throw new PrintAdapterError(
        'PRINTER_DISCONNECTED',
        'Impressora desconectada. Verifique se está ligada e próxima.'
      );
    }
    throw new PrintAdapterError(
      'PRINT_INTERRUPTED',
      'Falha durante a impressão. Você pode reimprimir o decalque.'
    );
  }
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
