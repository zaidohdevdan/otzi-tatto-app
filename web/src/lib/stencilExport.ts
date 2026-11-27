export class StencilExportError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'StencilExportError';
  }
}

export type ShareOutcome = 'shared' | 'downloaded';

function safeStencilFilename(jobId: string): string {
  const safeId = jobId.replace(/[^a-zA-Z0-9_-]/g, '');
  return `otzi-decalque-${safeId || Date.now()}.png`;
}

/**
 * Triggers a clean browser PNG download using a short-lived ObjectURL.
 */
export function downloadStencilBlob(blob: Blob, jobId: string): string {
  const filename = safeStencilFilename(jobId);
  const url = URL.createObjectURL(blob);
  try {
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    link.rel = 'noopener';
    document.body.appendChild(link);
    link.click();
    link.remove();
    return filename;
  } finally {
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
}

/**
 * Uses the OS-native Web Share API (Level 2 files) on iOS/Android/macOS,
 * gracefully falling back to file download on desktop browsers without file sharing.
 */
export async function shareStencilBlob(
  blob: Blob,
  jobId: string
): Promise<ShareOutcome> {
  const filename = safeStencilFilename(jobId);
  const file = new File([blob], filename, { type: 'image/png' });

  const nav = navigator as Navigator & {
    canShare?: (data?: ShareData) => boolean;
  };

  if (typeof nav.share === 'function') {
    const canShareFiles =
      typeof nav.canShare === 'function'
        ? nav.canShare({ files: [file] })
        : false;
    if (canShareFiles) {
      try {
        await nav.share({
          files: [file],
          title: 'Decalque Ötzi Tattoo',
          text: 'Decalque preparado no Ötzi Tattoo Studio',
        });
        return 'shared';
      } catch (err: unknown) {
        if (err instanceof DOMException && err.name === 'AbortError') {
          throw new StencilExportError('Compartilhamento cancelado.');
        }
        // Fallback to download if browser rejects share sheet invocation.
      }
    }
  }

  downloadStencilBlob(blob, jobId);
  return 'downloaded';
}
