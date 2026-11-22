import { PermissionsAndroid, Platform } from 'react-native';
import {
  ensureBluetoothPermissions,
  getLastUsedPrinter,
  listPairedPrinters,
  PrintAdapterError,
  printStencilRaster,
} from '@/features/print/printAdapter';

describe('printAdapter', () => {
  const originalOS = Platform.OS;
  const originalVersion = Platform.Version;

  afterEach(() => {
    Object.defineProperty(Platform, 'OS', {
      value: originalOS,
      configurable: true,
    });
    Object.defineProperty(Platform, 'Version', {
      value: originalVersion,
      configurable: true,
    });
    jest.restoreAllMocks();
  });

  it('requests Android 12+ Bluetooth permissions and throws PERMISSION_DENIED when rejected', async () => {
    Object.defineProperty(Platform, 'OS', {
      value: 'android',
      configurable: true,
    });
    Object.defineProperty(Platform, 'Version', {
      value: 33,
      configurable: true,
    });

    jest.spyOn(PermissionsAndroid, 'requestMultiple').mockResolvedValue({
      [PermissionsAndroid.PERMISSIONS.BLUETOOTH_SCAN]:
        PermissionsAndroid.RESULTS.DENIED,
      [PermissionsAndroid.PERMISSIONS.BLUETOOTH_CONNECT]:
        PermissionsAndroid.RESULTS.GRANTED,
    } as unknown as Awaited<
      ReturnType<typeof PermissionsAndroid.requestMultiple>
    >);

    await expect(ensureBluetoothPermissions()).rejects.toMatchObject({
      name: 'PrintAdapterError',
      code: 'PERMISSION_DENIED',
    });
  });

  it('lists dev simulator printer and remembers last used printer after printing', async () => {
    Object.defineProperty(Platform, 'OS', { value: 'ios', configurable: true });

    const printers = await listPairedPrinters();
    expect(printers.length).toBeGreaterThan(0);

    const progressUpdates: number[] = [];
    await printStencilRaster(
      printers[0],
      'data:image/png;base64,AAAA',
      384,
      (p) => progressUpdates.push(p)
    );

    expect(progressUpdates[progressUpdates.length - 1]).toBe(100);
    expect(getLastUsedPrinter()?.address).toBe(printers[0].address);
  });

  it('exposes PrintAdapterError with typed error code', () => {
    const err = new PrintAdapterError('OUT_OF_PAPER', 'Sem papel');
    expect(err.code).toBe('OUT_OF_PAPER');
    expect(err.message).toBe('Sem papel');
  });
});
