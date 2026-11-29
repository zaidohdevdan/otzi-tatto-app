import React from 'react';
import {
  CircleDot,
  Compass,
  Contrast,
  Grip,
  Image as ImageIcon,
  Layers,
  Palette,
  PenTool,
} from 'lucide-react';
import clsx from 'clsx';
import { CropRect, StencilMode } from '@/lib/types';

export interface StudioStyleOption {
  id: StencilMode;
  label: string;
  headerTitle: string;
  subtitle: string;
  sliderLabel: string;
  supportsStroke: boolean;
  showsInkWarning: boolean;
  supportsThreshold?: boolean;
  renderIcon: (active: boolean) => React.ReactNode;
}

export const STUDIO_STYLES: StudioStyleOption[] = [
  {
    id: 'original',
    label: 'Original',
    headerTitle: 'ORIGINAL',
    subtitle: 'Foto colorida',
    sliderLabel: '',
    supportsStroke: false,
    showsInkWarning: false,
    supportsThreshold: false,
    renderIcon: (active) => (
      <ImageIcon
        className={clsx(
          'h-4 w-4',
          active ? 'text-orange-400' : 'text-stone-400'
        )}
      />
    ),
  },
  {
    id: 'bw_realism',
    label: 'Realismo P&B',
    headerTitle: 'REALISMO P&B',
    subtitle: 'Tons contínuos',
    sliderLabel: 'Profundidade tonal',
    supportsStroke: false,
    showsInkWarning: false,
    renderIcon: (active) => (
      <Contrast
        className={clsx(
          'h-4 w-4',
          active ? 'text-orange-400' : 'text-stone-400'
        )}
      />
    ),
  },
  {
    id: 'color_realism',
    label: 'Colorido',
    headerTitle: 'REALISMO COLORIDO',
    subtitle: 'Flash colorido',
    sliderLabel: 'Contraste e vivacidade',
    supportsStroke: false,
    showsInkWarning: false,
    renderIcon: (active) => (
      <Palette
        className={clsx(
          'h-4 w-4',
          active ? 'text-orange-400' : 'text-stone-400'
        )}
      />
    ),
  },
  {
    id: 'stipple',
    label: 'Pontilhado',
    headerTitle: 'PONTILHADO',
    subtitle: 'Rastelado pro',
    sliderLabel: 'Densidade do pontilhado',
    supportsStroke: true,
    showsInkWarning: true,
    renderIcon: (active) => (
      <Grip
        className={clsx(
          'h-4 w-4',
          active ? 'text-orange-400' : 'text-stone-400'
        )}
      />
    ),
  },
  {
    id: 'studio_line',
    label: 'Lineart',
    headerTitle: 'LINEART',
    subtitle: 'Traço limpo',
    sliderLabel: 'Detalhe do traço',
    supportsStroke: true,
    showsInkWarning: true,
    renderIcon: (active) => (
      <PenTool
        className={clsx(
          'h-4 w-4',
          active ? 'text-orange-400' : 'text-stone-400'
        )}
      />
    ),
  },
  {
    id: 'shading_map',
    label: 'Mapa Sombra',
    headerTitle: 'MAPA DE SOMBRA',
    subtitle: 'Guias de realismo',
    sliderLabel: 'Nível de contornos',
    supportsStroke: true,
    showsInkWarning: true,
    renderIcon: (active) => (
      <Compass
        className={clsx(
          'h-4 w-4',
          active ? 'text-orange-400' : 'text-stone-400'
        )}
      />
    ),
  },
  {
    id: 'blackwork',
    label: 'Blackwork',
    headerTitle: 'BLACKWORK',
    subtitle: 'Preto sólido',
    sliderLabel: 'Peso do preto',
    supportsStroke: true,
    showsInkWarning: false,
    renderIcon: (active) => (
      <Layers
        className={clsx(
          'h-4 w-4',
          active ? 'text-orange-400' : 'text-stone-400'
        )}
      />
    ),
  },
  {
    id: 'dotwork',
    label: 'Dotwork',
    headerTitle: 'DOTWORK',
    subtitle: 'Fineline leve',
    sliderLabel: 'Leveza dos pontos',
    supportsStroke: true,
    showsInkWarning: true,
    renderIcon: (active) => (
      <CircleDot
        className={clsx(
          'h-4 w-4',
          active ? 'text-orange-400' : 'text-stone-400'
        )}
      />
    ),
  },
];

export const CROP_PRESETS: { label: string; value: CropRect | null }[] = [
  { label: 'Original', value: null },
  { label: 'Centro 80%', value: { x: 0.1, y: 0.1, width: 0.8, height: 0.8 } },
  { label: 'Foco 60%', value: { x: 0.2, y: 0.2, width: 0.6, height: 0.6 } },
  {
    label: 'Centro 75%',
    value: { x: 0.125, y: 0.125, width: 0.75, height: 0.75 },
  },
];

export function cropsMatch(a?: CropRect | null, b?: CropRect | null): boolean {
  if (!a && !b) return true;
  if (!a || !b) return false;
  return (
    a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height
  );
}
