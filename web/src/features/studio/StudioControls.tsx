import {
  Check,
  Crop,
  Eraser,
  FlipHorizontal2,
  RotateCw,
  Scissors,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Undo2,
} from 'lucide-react';
import clsx from 'clsx';
import {
  ERASER_TIP_PRESETS_MM,
  ERASER_TIP_STEP_MM,
  MAX_ERASER_TIP_MM,
  MIN_ERASER_TIP_MM,
} from '@/lib/eraserGeometry';
import {
  formatCm,
  getPhysicalWidthPresetsCm,
  maxStencilWidthCm,
  widthCmToScalePct,
} from '@/lib/stencilMetrics';
import {
  RotateDeg,
  StencilMode,
  StencilParams,
  StencilResult,
  StrokeWidth,
} from '@/lib/types';
import {
  CROP_PRESETS,
  STUDIO_STYLES,
  StudioStyleOption,
  cropsMatch,
} from './studioStyles';
import { StudioTab } from './useStudioShortcuts';

export interface StudioControlsProps {
  activeTab: StudioTab;
  activeStyle: StudioStyleOption;
  params: StencilParams;
  stencil: StencilResult | null;
  loading: boolean;
  aiExtracting: boolean;
  isDemo: boolean;
  sliderDraft: number;
  eraserTipMm: number;
  onSelectTab: (tab: StudioTab) => void;
  onSelectMode: (mode: StencilMode) => void;
  onSliderDraftChange: (value: number) => void;
  onCommitThreshold: (threshold: number) => void;
  onChangeParams: (next: StencilParams) => void;
  onRemoveBgAI?: () => void;
  onUseOriginal: () => void;
  onOpenCrop?: () => void;
  onEraserTipChange: (mm: number) => void;
  onUndoErase: () => void;
  onClearErase: () => void;
}

export function StudioControls({
  activeTab,
  activeStyle,
  params,
  stencil,
  loading,
  aiExtracting,
  isDemo,
  sliderDraft,
  eraserTipMm,
  onSelectTab,
  onSelectMode,
  onSliderDraftChange,
  onCommitThreshold,
  onChangeParams,
  onRemoveBgAI,
  onUseOriginal,
  onOpenCrop,
  onEraserTipChange,
  onUndoErase,
  onClearErase,
}: StudioControlsProps) {
  const widthPresetsCm = getPhysicalWidthPresetsCm();
  const currentWidthCm = (maxStencilWidthCm() * params.scalePct) / 100;

  return (
    <>
      {/* Inspector Tabs */}
      <div
        role="tablist"
        aria-label="Controles do estúdio"
        className="grid grid-cols-3 gap-1 border-b border-white/[0.06] bg-black/25 p-1"
      >
        {(
          [
            {
              id: 'refine',
              label: 'Refino',
              icon: <Sparkles className="h-3.5 w-3.5" />,
            },
            {
              id: 'adjust',
              label: 'Ajustes',
              icon: <SlidersHorizontal className="h-3.5 w-3.5" />,
            },
            {
              id: 'eraser',
              label: 'Borracha',
              icon: <Eraser className="h-3.5 w-3.5" />,
            },
          ] as const
        ).map((tab) => {
          const selected = activeTab === tab.id;
          return (
            <button
              key={tab.id}
              role="tab"
              aria-selected={selected}
              type="button"
              onClick={() => onSelectTab(tab.id)}
              className={clsx(
                'otzi-pressable inline-flex min-h-[32px] items-center justify-center gap-1.5 rounded-lg text-xs font-semibold transition-colors',
                selected ? 'bg-[#221d26] text-[#faf7f2]' : 'text-stone-400'
              )}
            >
              {tab.icon}
              <span>{tab.label}</span>
            </button>
          );
        })}
      </div>

      {/* Scrollable Inspector Body */}
      <div className="studio-scroll max-h-[min(235px,33dvh)] flex-1 px-3 py-2 sm:px-3.5 sm:py-2.5 lg:max-h-none">
        {activeTab === 'refine' ? (
          <div className="space-y-2">
            {/* Horizontal Style Strip (1 single line, no vertical scroll) */}
            <div className="flex items-center gap-1.5 overflow-x-auto pb-1 no-scrollbar -mx-0.5 px-0.5">
              {STUDIO_STYLES.map((style) => {
                const active = params.mode === style.id;
                return (
                  <button
                    key={style.id}
                    type="button"
                    aria-label={`Refino ${style.label}`}
                    aria-pressed={active}
                    onClick={() => onSelectMode(style.id)}
                    className={clsx(
                      'otzi-pressable flex shrink-0 items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-left transition-colors',
                      active
                        ? 'border-orange-500/70 bg-orange-950/35 text-[#faf7f2] shadow-xs'
                        : 'border-white/[0.08] bg-white/[0.02] text-stone-400 hover:text-stone-200'
                    )}
                  >
                    {style.renderIcon(active)}
                    <span className="text-[11px] font-semibold whitespace-nowrap">
                      {style.label}
                    </span>
                    {active ? (
                      <Check className="h-3 w-3 text-orange-400 ml-0.5" />
                    ) : null}
                  </button>
                );
              })}
            </div>

            {/* Style Threshold Slider or Original photo hint */}
            {activeStyle.supportsThreshold !== false ? (
              <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] px-3 py-2">
                <div className="mb-1 flex items-center justify-between text-xs">
                  <span className="font-medium text-stone-300">
                    {activeStyle.sliderLabel}
                  </span>
                  <span className="font-mono text-xs font-semibold tabular-nums text-orange-400">
                    {sliderDraft > 0 ? `+${sliderDraft}` : sliderDraft}
                  </span>
                </div>
                <input
                  type="range"
                  min={-50}
                  max={50}
                  step={1}
                  value={sliderDraft}
                  aria-label={activeStyle.sliderLabel}
                  onChange={(e) => onSliderDraftChange(Number(e.target.value))}
                  onPointerUp={() => onCommitThreshold(sliderDraft)}
                  onKeyUp={() => onCommitThreshold(sliderDraft)}
                  className="h-1.5 w-full cursor-pointer accent-orange-500"
                />
              </div>
            ) : (
              <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] px-3 py-2 text-[11px] leading-relaxed text-stone-400">
                Foto original colorida · Escolha um estilo de decalque acima
                (Lineart, Mapa Sombra, Realismo…) quando quiser aplicar filtros.
              </div>
            )}

            {isDemo ? (
              <p className="text-center text-[10px] text-stone-500">
                Todos os estilos liberados para prévia com marca d&apos;água ·
                Assine para baixar o PNG limpo.
              </p>
            ) : null}
          </div>
        ) : activeTab === 'adjust' ? (
          <div className="space-y-3">
            {/* AI RemoveBg + Mirror */}
            <div className="grid grid-cols-2 gap-2">
              <button
                type="button"
                aria-label="Remover fundo com IA (Ajustes)"
                aria-pressed={Boolean(stencil?.bgRemoved)}
                disabled={loading || aiExtracting || !stencil || !onRemoveBgAI}
                onClick={() => {
                  if (stencil?.bgRemoved) {
                    onUseOriginal();
                  } else {
                    onRemoveBgAI?.();
                  }
                }}
                className={clsx(
                  'otzi-pressable flex min-h-[40px] min-w-0 items-center justify-between gap-1 rounded-xl border px-2.5 text-[11px] font-medium disabled:opacity-50 min-[375px]:px-3 min-[375px]:text-xs',
                  stencil?.bgRemoved
                    ? 'border-orange-500/60 bg-orange-950/30 text-orange-200'
                    : 'border-white/[0.08] bg-white/[0.02] text-stone-300'
                )}
              >
                <span className="inline-flex min-w-0 items-center gap-1.5">
                  <Scissors className="h-3.5 w-3.5 shrink-0 text-orange-400" />
                  <span className="truncate">Remover fundo</span>
                </span>
                <span className="shrink-0 rounded bg-orange-600/20 px-1.5 py-0.5 text-[9px] font-bold uppercase text-orange-300">
                  {stencil?.bgRemoved ? 'Original' : 'IA'}
                </span>
              </button>

              <button
                type="button"
                aria-pressed={params.mirror}
                onClick={() =>
                  onChangeParams({ ...params, mirror: !params.mirror })
                }
                className={clsx(
                  'otzi-pressable flex min-h-[40px] min-w-0 items-center justify-between gap-1 rounded-xl border px-2.5 text-[11px] font-medium min-[375px]:px-3 min-[375px]:text-xs',
                  params.mirror
                    ? 'border-orange-500/60 bg-orange-950/30 text-orange-200'
                    : 'border-white/[0.08] bg-white/[0.02] text-stone-300'
                )}
              >
                <span className="inline-flex min-w-0 items-center gap-1.5">
                  <FlipHorizontal2 className="h-3.5 w-3.5 shrink-0" />
                  <span className="truncate">Espelhar</span>
                </span>
                <span className="shrink-0 text-[10px] font-bold uppercase">
                  {params.mirror ? 'On' : 'Off'}
                </span>
              </button>

              <button
                type="button"
                onClick={() =>
                  onChangeParams({
                    ...params,
                    rotateDeg: ((params.rotateDeg + 90) % 360) as RotateDeg,
                  })
                }
                className="otzi-pressable flex min-h-[40px] min-w-0 items-center justify-center gap-1.5 rounded-xl border border-white/[0.08] bg-white/[0.02] px-2.5 text-[11px] font-medium text-stone-200 min-[375px]:px-3 min-[375px]:text-xs"
              >
                <RotateCw className="h-3.5 w-3.5 shrink-0 text-stone-400" />
                <span className="truncate tabular-nums">
                  Girar ({params.rotateDeg}°)
                </span>
              </button>

              <button
                type="button"
                aria-pressed={params.invert}
                onClick={() =>
                  onChangeParams({ ...params, invert: !params.invert })
                }
                className={clsx(
                  'otzi-pressable flex min-h-[40px] min-w-0 items-center justify-between gap-1 rounded-xl border px-2.5 text-[11px] font-medium min-[375px]:px-3 min-[375px]:text-xs',
                  params.invert
                    ? 'border-orange-500/60 bg-orange-950/30 text-orange-200'
                    : 'border-white/[0.08] bg-white/[0.02] text-stone-300'
                )}
              >
                <span className="truncate">Inverter cores</span>
                <span className="shrink-0 text-[10px] font-bold uppercase">
                  {params.invert ? 'On' : 'Off'}
                </span>
              </button>
            </div>

            {/* Stroke width */}
            {activeStyle.supportsStroke ? (
              <div className="flex items-center justify-between gap-2 rounded-xl border border-white/[0.08] bg-white/[0.02] px-3 py-2">
                <span className="text-xs font-medium text-stone-300">
                  Espessura do traço
                </span>
                <div className="flex gap-1">
                  {([0, 1, 2] as StrokeWidth[]).map((sw) => (
                    <button
                      key={sw}
                      type="button"
                      onClick={() =>
                        onChangeParams({ ...params, strokeWidth: sw })
                      }
                      className={clsx(
                        'otzi-pressable rounded-lg border px-2.5 py-1 text-xs font-semibold tabular-nums',
                        params.strokeWidth === sw
                          ? 'border-orange-500/70 bg-orange-600/25 text-orange-300'
                          : 'border-white/[0.08] bg-black/30 text-stone-400'
                      )}
                    >
                      {sw === 0 ? 'Fino' : `+${sw}`}
                    </button>
                  ))}
                </div>
              </div>
            ) : null}

            {/* Crop presets */}
            <div className="space-y-1.5 rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-xs font-medium text-stone-300">
                  <Crop className="h-3.5 w-3.5 text-stone-400" />
                  Recortar
                </span>
                {onOpenCrop ? (
                  <button
                    type="button"
                    disabled={loading || !stencil}
                    onClick={onOpenCrop}
                    className="text-[11px] font-semibold text-orange-400 underline decoration-orange-500/40 underline-offset-2 hover:text-orange-300 disabled:opacity-45"
                  >
                    Recorte livre…
                  </button>
                ) : null}
              </div>
              <div className="grid grid-cols-2 gap-1.5 min-[375px]:grid-cols-4 min-[375px]:gap-1">
                {CROP_PRESETS.map((preset) => {
                  const selected = cropsMatch(params.crop, preset.value);
                  return (
                    <button
                      key={preset.label}
                      type="button"
                      onClick={() =>
                        onChangeParams({ ...params, crop: preset.value })
                      }
                      className={clsx(
                        'otzi-pressable rounded-lg border py-1.5 text-[11px] font-semibold',
                        selected
                          ? 'border-orange-500/70 bg-orange-600/20 text-orange-300'
                          : 'border-white/[0.07] bg-black/30 text-stone-400'
                      )}
                    >
                      {preset.label}
                    </button>
                  );
                })}
              </div>
            </div>

            {/* Physical width presets */}
            <div className="space-y-1.5 rounded-xl border border-white/[0.08] bg-white/[0.02] p-2.5">
              <div className="flex items-center justify-between text-xs">
                <span className="font-medium text-stone-300 tabular-nums">
                  Largura ({formatCm(currentWidthCm)} cm)
                </span>
                <div className="flex gap-1">
                  <button
                    type="button"
                    aria-label="Diminuir largura em 0,5 cm"
                    disabled={params.scalePct <= 25}
                    onClick={() =>
                      onChangeParams({
                        ...params,
                        scalePct: widthCmToScalePct(currentWidthCm - 0.5),
                      })
                    }
                    className="otzi-pressable rounded-lg border border-white/10 bg-black/40 px-2.5 py-0.5 font-bold text-stone-200 disabled:opacity-40"
                  >
                    −
                  </button>
                  <button
                    type="button"
                    aria-label="Aumentar largura em 0,5 cm"
                    disabled={params.scalePct >= 100}
                    onClick={() =>
                      onChangeParams({
                        ...params,
                        scalePct: widthCmToScalePct(currentWidthCm + 0.5),
                      })
                    }
                    className="otzi-pressable rounded-lg border border-white/10 bg-black/40 px-2.5 py-0.5 font-bold text-stone-200 disabled:opacity-40"
                  >
                    +
                  </button>
                </div>
              </div>
              <div className="grid grid-cols-2 gap-1.5 min-[375px]:grid-cols-4 min-[375px]:gap-1">
                {widthPresetsCm.map((p) => (
                  <button
                    key={p.scalePct}
                    type="button"
                    onClick={() =>
                      onChangeParams({ ...params, scalePct: p.scalePct })
                    }
                    className={clsx(
                      'otzi-pressable rounded-lg border py-1.5 text-[11px] font-semibold tabular-nums',
                      params.scalePct === p.scalePct
                        ? 'border-orange-500/70 bg-orange-600/20 text-orange-300'
                        : 'border-white/[0.07] bg-black/30 text-stone-400'
                    )}
                  >
                    {p.label}
                  </button>
                ))}
              </div>
            </div>
          </div>
        ) : (
          /* Eraser Controls */
          <div className="space-y-3">
            <div className="rounded-xl border border-white/[0.08] bg-white/[0.02] p-3">
              <div className="mb-2 flex items-center justify-between">
                <span className="text-xs font-medium text-stone-300">
                  Ponta da borracha
                </span>
                <span className="font-mono text-xs font-semibold tabular-nums text-orange-400">
                  {formatCm(eraserTipMm)} mm
                </span>
              </div>
              <input
                type="range"
                min={MIN_ERASER_TIP_MM}
                max={MAX_ERASER_TIP_MM}
                step={ERASER_TIP_STEP_MM}
                value={eraserTipMm}
                aria-label="Tamanho da ponta da borracha"
                onChange={(e) => onEraserTipChange(Number(e.target.value))}
                className="h-2 w-full cursor-pointer accent-orange-500"
              />
              <div className="mt-2.5 grid grid-cols-2 gap-1.5 min-[375px]:grid-cols-4">
                {ERASER_TIP_PRESETS_MM.map((mm) => (
                  <button
                    key={mm}
                    type="button"
                    onClick={() => onEraserTipChange(mm)}
                    className={clsx(
                      'otzi-pressable rounded-lg border py-1.5 text-[11px] font-semibold tabular-nums',
                      eraserTipMm === mm
                        ? 'border-orange-500/70 bg-orange-600/20 text-orange-300'
                        : 'border-white/[0.07] bg-black/30 text-stone-400'
                    )}
                  >
                    {formatCm(mm)} mm
                  </button>
                ))}
              </div>
            </div>

            <div className="grid grid-cols-2 gap-2">
              <button
                type="button"
                disabled={params.eraseStrokes.length === 0}
                onClick={onUndoErase}
                className="otzi-pressable inline-flex min-h-[40px] items-center justify-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.04] px-3 text-xs font-semibold text-stone-200 disabled:opacity-40"
              >
                <Undo2 className="h-3.5 w-3.5" />
                <span>Desfazer</span>
              </button>
              <button
                type="button"
                disabled={params.eraseStrokes.length === 0}
                onClick={onClearErase}
                className="otzi-pressable inline-flex min-h-[40px] items-center justify-center gap-1.5 rounded-xl border border-red-500/35 bg-red-950/25 px-3 text-xs font-semibold text-red-200 disabled:opacity-40"
              >
                <Trash2 className="h-3.5 w-3.5" />
                <span>Limpar</span>
              </button>
            </div>
          </div>
        )}
      </div>
    </>
  );
}
