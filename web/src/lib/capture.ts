import { StencilApiError, validateImageForUpload } from './stencilApi';
import { CapturedImage, CropRect, RotateDeg } from './types';

function loadImageElement(url: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => resolve(img);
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

function clamp01(v: number): number {
  if (!Number.isFinite(v)) return 0;
  return Math.max(0, Math.min(1, v));
}

export async function prepareCapturedFile(file: File): Promise<CapturedImage> {
  validateImageForUpload(file.size, file.type);
  const previewUrl = URL.createObjectURL(file);
  try {
    const img = await loadImageElement(previewUrl);
    return {
      file,
      previewUrl,
      width: img.naturalWidth || 1000,
      height: img.naturalHeight || 1000,
      fileSize: file.size,
      mimeType: file.type || 'image/jpeg',
    };
  } catch (err) {
    URL.revokeObjectURL(previewUrl);
    throw err;
  }
}

export async function cropAndRotateImageFile(
  file: File,
  crop: CropRect | null,
  rotateDeg: RotateDeg = 0
): Promise<File> {
  const isFullCrop =
    !crop ||
    (crop.x <= 0.002 &&
      crop.y <= 0.002 &&
      crop.width >= 0.996 &&
      crop.height >= 0.996);
  if (isFullCrop && rotateDeg === 0) {
    return file;
  }

  const srcUrl = URL.createObjectURL(file);
  try {
    const img = await loadImageElement(srcUrl);
    const srcW = Math.max(1, img.naturalWidth || 1);
    const srcH = Math.max(1, img.naturalHeight || 1);
    const rotCanvas = document.createElement('canvas');
    const swapped = rotateDeg === 90 || rotateDeg === 270;
    const rotW = swapped ? srcH : srcW;
    const rotH = swapped ? srcW : srcH;
    rotCanvas.width = rotW;
    rotCanvas.height = rotH;
    const rCtx = rotCanvas.getContext('2d');
    if (!rCtx) {
      throw new StencilApiError(
        'Seu navegador não liberou aceleração de canvas para recortar a imagem.'
      );
    }
    rCtx.translate(rotW / 2, rotH / 2);
    rCtx.rotate((rotateDeg * Math.PI) / 180);
    rCtx.drawImage(img, -srcW / 2, -srcH / 2, srcW, srcH);

    const cx = crop ? clamp01(crop.x) : 0;
    const cy = crop ? clamp01(crop.y) : 0;
    const cw = crop ? Math.max(0.02, Math.min(1 - cx, crop.width)) : 1;
    const ch = crop ? Math.max(0.02, Math.min(1 - cy, crop.height)) : 1;

    const minCropPx = Math.min(16, rotW);
    const minCropPy = Math.min(16, rotH);
    const sw = Math.max(minCropPx, Math.min(rotW, Math.round(cw * rotW)));
    const sh = Math.max(minCropPy, Math.min(rotH, Math.round(ch * rotH)));
    const sx = Math.max(0, Math.min(rotW - sw, Math.round(cx * rotW)));
    const sy = Math.max(0, Math.min(rotH - sh, Math.round(cy * rotH)));

    const maxSide = 2400;
    const scale = Math.min(1, maxSide / Math.max(sw, sh));
    const outW = Math.max(16, Math.round(sw * scale));
    const outH = Math.max(16, Math.round(sh * scale));

    const outCanvas = document.createElement('canvas');
    outCanvas.width = outW;
    outCanvas.height = outH;
    const oCtx = outCanvas.getContext('2d');
    if (!oCtx) {
      return file;
    }
    oCtx.fillStyle = '#ffffff';
    oCtx.fillRect(0, 0, outW, outH);
    oCtx.drawImage(rotCanvas, sx, sy, sw, sh, 0, 0, outW, outH);

    const outMime =
      file.type === 'image/png' || Math.max(outW, outH) <= 1200
        ? 'image/png'
        : 'image/jpeg';
    const blob = await new Promise<Blob | null>((resolve) =>
      outCanvas.toBlob(
        resolve,
        outMime,
        outMime === 'image/jpeg' ? 0.96 : undefined
      )
    );
    if (!blob) {
      return file;
    }
    const baseName = file.name.replace(/\.[^.]+$/, '') || 'arte';
    const ext = outMime === 'image/png' ? 'png' : 'jpg';
    return new File([blob], `${baseName}-recorte.${ext}`, {
      type: outMime,
      lastModified: Date.now(),
    });
  } finally {
    URL.revokeObjectURL(srcUrl);
  }
}
