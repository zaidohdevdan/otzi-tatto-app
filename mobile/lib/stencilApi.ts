import { CapturedImage, StencilParams, StencilResult } from './types';

const MAX_UPLOAD_BYTES = 10 * 1024 * 1024; // 10 MB
const REQUEST_TIMEOUT_MS = 10_000;

const API_BASE_URL = process.env.EXPO_PUBLIC_API_URL ?? 'http://localhost:8080';

export class StencilApiError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'StencilApiError';
  }
}

/**
 * Validates image size before upload (max 10 MB per project guidelines).
 */
export function validateImageForUpload(image: CapturedImage): void {
  if (image.fileSize !== undefined && image.fileSize > MAX_UPLOAD_BYTES) {
    throw new StencilApiError(
      'A imagem excede o limite de 10 MB. Escolha uma foto menor ou reduza a resolução.'
    );
  }
}

/**
 * Sends the captured image as multipart/form-data to the Go Stencil Engine.
 * Falls back to local preview URI in dev mode when backend is unreachable.
 */
export async function generateStencil(
  image: CapturedImage,
  params: StencilParams
): Promise<StencilResult> {
  validateImageForUpload(image);

  const formData = new FormData();
  formData.append('image', {
    uri: image.uri,
    name: 'art.jpg',
    type: image.mimeType ?? 'image/jpeg',
  } as unknown as Blob);
  formData.append('threshold', String(params.threshold));
  formData.append('invert', String(params.invert));
  formData.append('width_mm', String(params.printerWidthMm));

  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  const startedAt = Date.now();

  try {
    const response = await fetch(`${API_BASE_URL}/api/v1/stencil`, {
      method: 'POST',
      body: formData,
      signal: controller.signal,
    });

    if (!response.ok) {
      const errorText = await response.text().catch(() => '');
      throw new StencilApiError(
        errorText || 'Não foi possível processar o decalque. Tente novamente.'
      );
    }

    const jobId =
      response.headers.get('X-Stencil-Job-Id') ?? `local-${Date.now()}`;
    const algorithmHeader = response.headers.get('X-Stencil-Algorithm');
    const algorithm: 'otsu' | 'sauvola' =
      algorithmHeader === 'sauvola' ? 'sauvola' : 'otsu';

    const blob = await response.blob();
    const previewUri = await blobToDataUri(blob);
    const widthPx = params.printerWidthMm === 80 ? 576 : 384;

    return {
      jobId,
      previewUri,
      widthPx,
      heightPx: Math.round((image.height / Math.max(image.width, 1)) * widthPx),
      processingMs: Date.now() - startedAt,
      algorithm,
    };
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    if (error instanceof Error && error.name === 'AbortError') {
      throw new StencilApiError(
        'O processamento demorou mais que o esperado. Tente novamente.'
      );
    }

    // In local UI development without the Go backend running, return the image URI
    // so the 3-tap UI flow can be inspected and tested end-to-end.
    if (__DEV__) {
      const widthPx = params.printerWidthMm === 80 ? 576 : 384;
      return {
        jobId: `dev-${Date.now()}`,
        previewUri: image.uri,
        widthPx,
        heightPx: Math.round(
          (image.height / Math.max(image.width, 1)) * widthPx
        ),
        processingMs: Date.now() - startedAt,
        algorithm: 'otsu',
      };
    }

    throw new StencilApiError(
      'Sem conexão com o servidor de decalque. Verifique sua rede e tente novamente.'
    );
  } finally {
    clearTimeout(timeoutId);
  }
}

/**
 * Reprocesses only stages 6-8 (binarization/inversion) on the backend using jobId
 * without re-uploading the original photo.
 */
export async function reprocessStencil(
  jobId: string,
  image: CapturedImage,
  params: StencilParams
): Promise<StencilResult> {
  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  const startedAt = Date.now();

  try {
    const response = await fetch(
      `${API_BASE_URL}/api/v1/stencil/${jobId}/reprocess`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          threshold: params.threshold,
          invert: params.invert,
          width_mm: params.printerWidthMm,
        }),
        signal: controller.signal,
      }
    );

    if (!response.ok) {
      throw new StencilApiError('Erro ao ajustar o limiar do decalque.');
    }

    const blob = await response.blob();
    const previewUri = await blobToDataUri(blob);
    const widthPx = params.printerWidthMm === 80 ? 576 : 384;

    return {
      jobId,
      previewUri,
      widthPx,
      heightPx: Math.round((image.height / Math.max(image.width, 1)) * widthPx),
      processingMs: Date.now() - startedAt,
      algorithm: 'otsu',
    };
  } catch (error: unknown) {
    if (error instanceof StencilApiError) {
      throw error;
    }
    if (__DEV__) {
      const widthPx = params.printerWidthMm === 80 ? 576 : 384;
      return {
        jobId,
        previewUri: image.uri,
        widthPx,
        heightPx: Math.round(
          (image.height / Math.max(image.width, 1)) * widthPx
        ),
        processingMs: Date.now() - startedAt,
        algorithm: 'otsu',
      };
    }
    throw new StencilApiError('Não foi possível atualizar o preview.');
  } finally {
    clearTimeout(timeoutId);
  }
}

function blobToDataUri(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onloadend = () => {
      if (typeof reader.result === 'string') {
        resolve(reader.result);
      } else {
        reject(new StencilApiError('Falha ao ler imagem processada.'));
      }
    };
    reader.onerror = () =>
      reject(new StencilApiError('Falha ao ler imagem processada.'));
    reader.readAsDataURL(blob);
  });
}
