import { StencilMode } from './types';

export type StudioDemoSampleId =
  'lion-realism' | 'rose-dagger' | 'mandala-dotwork';

export interface StudioDemoSample {
  id: StudioDemoSampleId;
  title: string;
  subtitle: string;
  badge: string;
  recommendedMode: StencilMode;
  filename: string;
  imageUrl: string;
  alt: string;
}

export const STUDIO_DEMO_SAMPLES: StudioDemoSample[] = [
  {
    id: 'lion-realism',
    title: 'Leão P&B',
    subtitle: 'Luz, sombra e textura',
    badge: 'Realismo P&B',
    recommendedMode: 'bw_realism',
    filename: 'exemplo-leao-realismo.jpg',
    imageUrl: '/samples/lion-realism.jpg',
    alt: 'Tatuagem real de leão em realismo preto e cinza no antebraço',
  },
  {
    id: 'rose-dagger',
    title: 'Rosa & Adaga',
    subtitle: 'Contraste flash colorido',
    badge: 'Colorido',
    recommendedMode: 'color_realism',
    filename: 'exemplo-rosa-adaga.jpg',
    imageUrl: '/samples/rose-dagger.jpg',
    alt: 'Tatuagem real colorida neotradicional de rosa vermelha com adaga no antebraço',
  },
  {
    id: 'mandala-dotwork',
    title: 'Mandala Fine',
    subtitle: 'Traço fino e simetria',
    badge: 'Dotwork',
    recommendedMode: 'dotwork',
    filename: 'exemplo-mandala-dotwork.jpg',
    imageUrl: '/samples/mandala-dotwork.jpg',
    alt: 'Tatuagem real ornamental de mandala em fineline e pontilhismo no antebraço',
  },
];

// Minimal valid 1x1 white PNG bytes used only as fallback when network/fetch is unavailable (e.g., jsdom tests).
const FALLBACK_1X1_PNG = new Uint8Array([
  0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49,
  0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x02,
  0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44,
  0x41, 0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00, 0x00, 0x03, 0x01, 0x01,
  0x00, 0x18, 0xdd, 0x8d, 0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44,
  0xae, 0x42, 0x60, 0x82,
]);

function fallbackSampleFile(meta: StudioDemoSample): File {
  return new File([FALLBACK_1X1_PNG], meta.filename.replace(/\.jpg$/, '.png'), {
    type: 'image/png',
  });
}

export async function buildSampleFile(
  sampleId: StudioDemoSampleId
): Promise<File> {
  const meta =
    STUDIO_DEMO_SAMPLES.find((s) => s.id === sampleId) ??
    STUDIO_DEMO_SAMPLES[0];

  if (typeof fetch !== 'function') {
    return fallbackSampleFile(meta);
  }

  try {
    const res = await fetch(meta.imageUrl);
    if (!res.ok) {
      return fallbackSampleFile(meta);
    }
    const blob = await res.blob();
    if (!blob || blob.size === 0) {
      return fallbackSampleFile(meta);
    }
    return new File([blob], meta.filename, {
      type: blob.type || 'image/jpeg',
    });
  } catch {
    return fallbackSampleFile(meta);
  }
}
