import { Platform } from 'react-native';
import { File, Paths } from 'expo-file-system';
import * as MediaLibrary from 'expo-media-library';
import * as Sharing from 'expo-sharing';

export class StencilExportError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'StencilExportError';
  }
}

export type DownloadOutcome = 'saved' | 'shared';

/**
 * Resolves a stencil URI (data URI, remote URL, content:// URI, or local file URI)
 * into a local file:// URI suitable for Sharing.shareAsync and MediaLibrary.saveToLibraryAsync.
 */
async function resolveLocalStencilUri(
  previewUri: string,
  jobId: string
): Promise<string> {
  const safeId = jobId.replace(/[^a-zA-Z0-9_-]/g, '');
  const filename = `otzi-decalque-${safeId || Date.now()}.png`;
  const targetFile = new File(Paths.cache, filename);

  if (previewUri.startsWith('data:')) {
    const base64Index = previewUri.indexOf('base64,');
    if (base64Index === -1) {
      throw new StencilExportError(
        'Formato de imagem inválido para exportação.'
      );
    }
    const base64Payload = previewUri.slice(base64Index + 'base64,'.length);
    targetFile.create({ overwrite: true });
    targetFile.write(base64Payload, { encoding: 'base64' });
    return targetFile.uri;
  }

  if (previewUri.startsWith('http://') || previewUri.startsWith('https://')) {
    const downloaded = await File.downloadFileAsync(previewUri, targetFile, {
      idempotent: true,
    });
    return downloaded.uri;
  }

  if (previewUri.startsWith('content://')) {
    const sourceFile = new File(previewUri);
    sourceFile.copy(targetFile);
    return targetFile.uri;
  }

  return previewUri;
}

/**
 * Opens the native OS share sheet with the generated stencil image.
 */
export async function shareStencilImage(
  previewUri: string,
  jobId: string
): Promise<void> {
  const available = await Sharing.isAvailableAsync();
  if (!available) {
    throw new StencilExportError(
      'Compartilhamento não disponível neste dispositivo.'
    );
  }

  const localUri = await resolveLocalStencilUri(previewUri, jobId);
  await Sharing.shareAsync(localUri, {
    mimeType: 'image/png',
    dialogTitle: 'Compartilhar decalque',
  });
}

/**
 * Saves the generated stencil image to the device's photo gallery.
 * Falls back to the native share/save sheet when MediaLibrary is restricted (e.g. Expo Go).
 */
export async function downloadStencilImage(
  previewUri: string,
  jobId: string
): Promise<DownloadOutcome> {
  const isAndroidScopedStorage =
    Platform.OS === 'android' &&
    typeof Platform.Version === 'number' &&
    Platform.Version >= 29;

  if (!isAndroidScopedStorage) {
    const permission = await MediaLibrary.requestPermissionsAsync(true);
    if (!permission.granted) {
      throw new StencilExportError(
        'Permissão negada para salvar na galeria. Libere o acesso nas configurações do aparelho.'
      );
    }
  }

  const localUri = await resolveLocalStencilUri(previewUri, jobId);
  try {
    await MediaLibrary.saveToLibraryAsync(localUri);
    return 'saved';
  } catch (err: unknown) {
    if (__DEV__) {
      const detail = err instanceof Error ? err.message : '';
      console.warn('[stencilExport] saveToLibraryAsync failed:', detail);
    }

    const canShare = await Sharing.isAvailableAsync();
    if (canShare) {
      await Sharing.shareAsync(localUri, {
        mimeType: 'image/png',
        dialogTitle: 'Salvar decalque',
      });
      return 'shared';
    }

    throw new StencilExportError(
      'Não foi possível salvar o decalque na galeria.'
    );
  }
}
