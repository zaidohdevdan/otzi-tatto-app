import { Platform } from 'react-native';
import * as MediaLibrary from 'expo-media-library';
import * as Sharing from 'expo-sharing';
import {
  downloadStencilImage,
  shareStencilImage,
  StencilExportError,
} from '@/lib/stencilExport';

const mockCreate = jest.fn();
const mockWrite = jest.fn();

jest.mock('expo-file-system', () => ({
  Paths: { cache: { uri: 'file:///cache' } },
  File: jest.fn().mockImplementation((_dir: unknown, name: string) => ({
    uri: `file:///cache/${name}`,
    create: mockCreate,
    write: mockWrite,
  })),
}));

jest.mock('expo-sharing', () => ({
  isAvailableAsync: jest.fn(),
  shareAsync: jest.fn(),
}));

jest.mock('expo-media-library', () => ({
  requestPermissionsAsync: jest.fn(),
  saveToLibraryAsync: jest.fn(),
}));

describe('stencilExport', () => {
  beforeEach(() => {
    jest.clearAllMocks();
  });

  describe('shareStencilImage', () => {
    it('throws StencilExportError when sharing is unavailable', async () => {
      (Sharing.isAvailableAsync as jest.Mock).mockResolvedValue(false);

      await expect(
        shareStencilImage('data:image/png;base64,AAAA', 'job-1')
      ).rejects.toThrow(StencilExportError);
      expect(Sharing.shareAsync).not.toHaveBeenCalled();
    });

    it('writes base64 data URI to cache and opens share sheet', async () => {
      (Sharing.isAvailableAsync as jest.Mock).mockResolvedValue(true);
      (Sharing.shareAsync as jest.Mock).mockResolvedValue(undefined);

      await shareStencilImage('data:image/png;base64,AAAA', 'job-1');

      expect(mockCreate).toHaveBeenCalledWith({ overwrite: true });
      expect(mockWrite).toHaveBeenCalledWith('AAAA', { encoding: 'base64' });
      expect(Sharing.shareAsync).toHaveBeenCalledWith(
        'file:///cache/otzi-decalque-job-1.png',
        expect.objectContaining({ mimeType: 'image/png' })
      );
    });
  });

  describe('downloadStencilImage', () => {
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
    });

    it('throws StencilExportError when media library permission is denied on iOS', async () => {
      Object.defineProperty(Platform, 'OS', {
        value: 'ios',
        configurable: true,
      });
      (MediaLibrary.requestPermissionsAsync as jest.Mock).mockResolvedValue({
        granted: false,
      });

      await expect(
        downloadStencilImage('file:///tmp/decalque.png', 'job-2')
      ).rejects.toThrow(StencilExportError);
      expect(MediaLibrary.saveToLibraryAsync).not.toHaveBeenCalled();
    });

    it('saves local file to gallery on Android 10+ without requesting legacy permission', async () => {
      Object.defineProperty(Platform, 'OS', {
        value: 'android',
        configurable: true,
      });
      Object.defineProperty(Platform, 'Version', {
        value: 33,
        configurable: true,
      });
      (MediaLibrary.saveToLibraryAsync as jest.Mock).mockResolvedValue(
        undefined
      );

      const outcome = await downloadStencilImage(
        'file:///tmp/decalque.png',
        'job-2'
      );

      expect(outcome).toBe('saved');
      expect(MediaLibrary.requestPermissionsAsync).not.toHaveBeenCalled();
      expect(MediaLibrary.saveToLibraryAsync).toHaveBeenCalledWith(
        'file:///tmp/decalque.png'
      );
    });

    it('falls back to share sheet when saveToLibraryAsync fails and sharing is available', async () => {
      Object.defineProperty(Platform, 'OS', {
        value: 'android',
        configurable: true,
      });
      Object.defineProperty(Platform, 'Version', {
        value: 33,
        configurable: true,
      });
      const warnSpy = jest.spyOn(console, 'warn').mockImplementation(() => {});
      (MediaLibrary.saveToLibraryAsync as jest.Mock).mockRejectedValue(
        new Error('MediaLibrary permission missing in Expo Go')
      );
      (Sharing.isAvailableAsync as jest.Mock).mockResolvedValue(true);
      (Sharing.shareAsync as jest.Mock).mockResolvedValue(undefined);

      const outcome = await downloadStencilImage(
        'file:///tmp/decalque.png',
        'job-3'
      );

      expect(outcome).toBe('shared');
      expect(Sharing.shareAsync).toHaveBeenCalledWith(
        'file:///tmp/decalque.png',
        expect.objectContaining({ mimeType: 'image/png' })
      );

      warnSpy.mockRestore();
    });

    it('throws StencilExportError when both saveToLibraryAsync and sharing fail', async () => {
      Object.defineProperty(Platform, 'OS', {
        value: 'android',
        configurable: true,
      });
      Object.defineProperty(Platform, 'Version', {
        value: 33,
        configurable: true,
      });
      const warnSpy = jest.spyOn(console, 'warn').mockImplementation(() => {});
      (MediaLibrary.saveToLibraryAsync as jest.Mock).mockRejectedValue(
        new Error('MediaLibrary permission missing in Expo Go')
      );
      (Sharing.isAvailableAsync as jest.Mock).mockResolvedValue(false);

      await expect(
        downloadStencilImage('file:///tmp/decalque.png', 'job-4')
      ).rejects.toThrow(StencilExportError);

      warnSpy.mockRestore();
    });
  });
});
