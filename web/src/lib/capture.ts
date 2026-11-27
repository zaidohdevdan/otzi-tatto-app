import { StencilApiError, validateImageForUpload } from './stencilApi';
import { CapturedImage } from './types';

function loadImageDimensions(url: string): Promise<{ w: number; h: number }> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => {
      resolve({
        w: img.naturalWidth || 1000,
        h: img.naturalHeight || 1000,
      });
    };
    img.onerror = () => {
      reject(
        new StencilApiError(
          'Não foi possível ler esta imagem. Tente outro arquivo.'
        )
      );
    };
    img.src = url;
  });
}

export async function prepareCapturedFile(file: File): Promise<CapturedImage> {
  validateImageForUpload(file.size, file.type);
  const previewUrl = URL.createObjectURL(file);
  try {
    const dims = await loadImageDimensions(previewUrl);
    return {
      file,
      previewUrl,
      width: dims.w,
      height: dims.h,
      fileSize: file.size,
      mimeType: file.type || 'image/jpeg',
    };
  } catch (err) {
    URL.revokeObjectURL(previewUrl);
    throw err;
  }
}
