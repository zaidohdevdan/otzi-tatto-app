import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  Check,
  CircleDot,
  Compass,
  Contrast,
  Crop,
  Crown,
  Download,
  Eraser,
  FlipHorizontal2,
  Grip,
  Headset,
  Layers,
  Palette,
  PenTool,
  RotateCcw,
  RotateCw,
  Scissors,
  Share2,
  SlidersHorizontal,
  Sparkles,
  SplitSquareHorizontal,
  Trash2,
  Undo2,
  User as UserIcon,
  Wand2,
  ZoomIn,
  ZoomOut,
} from 'lucide-react';
import { toast } from 'sonner';
import clsx from 'clsx';
import {
  DEFAULT_ERASER_TIP_MM,
  ERASER_TIP_PRESETS_MM,
  ERASER_TIP_STEP_MM,
  MAX_ERASER_TIP_MM,
  MIN_ERASER_TIP_MM,
} from '@/lib/eraserGeometry';
import {
  downloadStencilBlob,
  shareStencilBlob,
  StencilExportError,
} from '@/lib/stencilExport';
import {
  classifyInkCoverage,
  computePhysicalSizeCm,
  formatCm,
  formatSizeCm,
  getPhysicalWidthPresetsCm,
  maxStencilWidthCm,
  widthCmToScalePct,
} from '@/lib/stencilMetrics';
import {
  AuthUser,
  CanvasSurface,
  CropRect,
  EraseStroke,
  PlanStatus,
  PlanTier,
  RotateDeg,
  StencilMode,
  StencilParams,
  StencilResult,
  StrokeWidth,
} from '@/lib/types';
import { StencilCanvas } from './StencilCanvas';

export interface StencilStudioProps {
  originalUrl: string;
  stencil: StencilResult | null;
  params: StencilParams;
  loading: boolean;
  aiExtracting: boolean;
  aiTask?: 'extract' | 'remove_bg' | null;
  hasAiCache: boolean;
  hasBgCache?: boolean;
  planTier: PlanTier;
  plan?: PlanStatus;
  user: AuthUser | null;
  error: string | null;
  onChangeParams: (next: StencilParams) => void;
  onCommitThreshold: (threshold: number) => void;
  onExtractAI: () => void;
  onRemoveBgAI?: () => void;
  onUseOriginal: () => void;
  onOpenPaywall: (reason?: string) => void;
  onOpenAuth: () => void;
  onOpenSac: () => void;
  onOpenCrop?: () => void;
  onRetake: () => void;
}

interface StudioStyleOption {
  id: StencilMode;
  label: string;
  headerTitle: string;
  subtitle: string;
  sliderLabel: string;
  supportsStroke: boolean;
  showsInkWarning: boolean;
  renderIcon: (active: boolean) => React.ReactNode;
}

const STUDIO_STYLES: StudioStyleOption[] = [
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

const CROP_PRESETS: { label: string; value: CropRect | null }[] = [
  { label: 'Original', value: null },
  { label: 'Centro 80%', value: { x: 0.1, y: 0.1, width: 0.8, height: 0.8 } },
  { label: 'Foco 60%', value: { x: 0.2, y: 0.2, width: 0.6, height: 0.6 } },
  {
    label: 'Centro 75%',
    value: { x: 0.125, y: 0.125, width: 0.75, height: 0.75 },
  },
];

function cropsMatch(a?: CropRect | null, b?: CropRect | null): boolean {
  if (!a && !b) return true;
  if (!a || !b) return false;
  return (
    a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height
  );
}

export function StencilStudio({
  originalUrl,
  stencil,
  params,
  loading,
  aiExtracting,
  aiTask = null,
  hasAiCache,
  hasBgCache = false,
  planTier,
  plan,
  user,
  error,
  onChangeParams,
  onCommitThreshold,
  onExtractAI,
  onRemoveBgAI,
  onUseOriginal,
  onOpenPaywall,
  onOpenAuth,
  onOpenSac,
  onOpenCrop,
  onRetake,
}: StencilStudioProps) {
  const isDemo = planTier === 'demo' || Boolean(stencil?.locked);
  const [activeTab, setActiveTab] = useState<'refine' | 'adjust' | 'eraser'>(
    'refine'
  );
  const [surface, setSurface] = useState<CanvasSurface>('paper');
  const [zoomed, setZoomed] = useState(false);
  const [compareMode, setCompareMode] = useState(false);
  const [eraserTipMm, setEraserTipMm] = useState(DEFAULT_ERASER_TIP_MM);
  const [sliderDraft, setSliderDraft] = useState(params.threshold);
  const [exporting, setExporting] = useState<'share' | 'download' | null>(null);

  useEffect(() => {
    setSliderDraft(params.threshold);
  }, [params.threshold]);

  const eraserActive = activeTab === 'eraser' && !compareMode;
  const activeStyle =
    STUDIO_STYLES.find((s) => s.id === params.mode) ?? STUDIO_STYLES[3];

  const physicalSize = stencil
    ? computePhysicalSizeCm(stencil.widthPx, stencil.heightPx, params.scalePct)
    : null;
  const inkStatus =
    activeStyle.showsInkWarning && stencil?.inkCoveragePct !== undefined
      ? classifyInkCoverage(stencil.inkCoveragePct)
      : null;

  const widthPresetsCm = getPhysicalWidthPresetsCm();
  const currentWidthCm = (maxStencilWidthCm() * params.scalePct) / 100;

  const setMode = (mode: StencilMode) => {
    if (params.mode !== mode) {
      onChangeParams({ ...params, mode });
    }
  };

  const handleCommitEraseStroke = (stroke: EraseStroke) => {
    onChangeParams({
      ...params,
      eraseStrokes: [...params.eraseStrokes, stroke],
    });
  };

  const handleUndoErase = () => {
    if (params.eraseStrokes.length === 0) return;
    onChangeParams({
      ...params,
      eraseStrokes: params.eraseStrokes.slice(0, -1),
    });
  };

  const handleClearErase = () => {
    if (params.eraseStrokes.length === 0) return;
    onChangeParams({ ...params, eraseStrokes: [] });
  };

  // Zero-animation keyboard shortcuts on desktop (emil-design-eng).
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.isContentEditable)
      ) {
        return;
      }
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'z') {
        if (params.eraseStrokes.length > 0) {
          e.preventDefault();
          onChangeParams({
            ...params,
            eraseStrokes: params.eraseStrokes.slice(0, -1),
          });
        }
        return;
      }
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const key = e.key.toLowerCase();
      if (key === 'c' && stencil) {
        setCompareMode((v) => !v);
      } else if (key === 'e') {
        setCompareMode(false);
        setActiveTab((prev) => (prev === 'eraser' ? 'refine' : 'eraser'));
      } else if (key === 'm') {
        onChangeParams({ ...params, mirror: !params.mirror });
      } else if (key === 'i') {
        onChangeParams({ ...params, invert: !params.invert });
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [params, stencil, onChangeParams]);

  const handleShare = async () => {
    if (!stencil) return;
    if (isDemo) {
      onOpenPaywall(
        "Assine o plano Plus ou Pro para compartilhar sem marca d'água."
      );
      return;
    }
    setExporting('share');
    try {
      const outcome = await shareStencilBlob(stencil.blob, stencil.jobId);
      toast.success(
        outcome === 'shared'
          ? 'Decalque compartilhado.'
          : 'Decalque salvo em PNG.'
      );
    } catch (err: unknown) {
      if (err instanceof StencilExportError) {
        toast.message(err.message);
      } else {
        toast.error('Não foi possível compartilhar a arte.');
      }
    } finally {
      setExporting(null);
    }
  };

  const handleDownload = () => {
    if (!stencil) return;
    if (isDemo) {
      onOpenPaywall(
        "Assine o plano Plus ou Pro para baixar o PNG limpo sem marca d'água."
      );
      return;
    }
    setExporting('download');
    try {
      const filename = downloadStencilBlob(stencil.blob, stencil.jobId);
      toast.success(`Decalque salvo: ${filename}`);
    } catch {
      toast.error('Não foi possível baixar o decalque.');
    } finally {
      setExporting(null);
    }
  };

  const firstName = user?.name?.trim().split(/\s+/)[0] || '';

  return (
    <div className="flex h-[100dvh] flex-col overflow-hidden bg-[#070607] text-[#faf7f2]">
      {/* Studio Top Bar */}
      <header className="safe-top z-20 shrink-0 border-b border-white/[0.07] bg-[#0a090c]/95 px-2.5 pb-2.5 min-[375px]:px-3 sm:px-5">
        <div className="flex h-9 w-full items-center justify-between gap-2 sm:h-10">
          <div className="flex min-w-0 flex-1 items-center gap-2 min-[375px]:gap-2.5">
            <button
              type="button"
              onClick={onRetake}
              aria-label="Refazer foto da arte"
              className="otzi-pressable otzi-hover-surface inline-flex h-8 sm:h-9 shrink-0 items-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.04] px-2.5 text-xs font-semibold text-stone-200"
            >
              <RotateCcw className="h-3.5 w-3.5" />
              <span className="hidden min-[360px]:inline">Refazer</span>
            </button>

            <div className="min-w-0 flex-1 flex flex-col justify-center">
              <div className="flex items-center gap-1.5 min-w-0">
                <h1 className="truncate font-display text-base tracking-wider text-[#faf7f2] min-[375px]:text-lg sm:text-xl leading-none">
                  {activeStyle.headerTitle}
                </h1>
                {stencil?.aiExtracted ? (
                  <span className="inline-flex shrink-0 items-center gap-1 rounded-full border border-orange-500/40 bg-orange-950/50 px-1.5 py-0.5 text-[9px] font-bold uppercase tracking-wider text-orange-300">
                    <Sparkles className="h-2.5 w-2.5" />
                    {stencil.hdExtracted ? 'HD' : 'IA'}
                  </span>
                ) : null}
              </div>

              {stencil ? (
                <div
                  title={
                    stencil.processingMs
                      ? `Tempo de processamento: ${stencil.processingMs} ms`
                      : undefined
                  }
                  className="mt-0.5 flex items-center gap-1.5 text-[10.5px] tabular-nums text-stone-400 overflow-hidden whitespace-nowrap text-ellipsis leading-tight"
                >
                  {physicalSize ? (
                    <span className="shrink-0">
                      {formatSizeCm(
                        physicalSize.widthCm,
                        physicalSize.heightCm
                      )}
                    </span>
                  ) : null}
                  {inkStatus && stencil.inkCoveragePct !== undefined ? (
                    <>
                      <span className="text-stone-600">·</span>
                      <span
                        className={clsx(
                          'truncate font-medium',
                          inkStatus.tone === 'emerald' && 'text-emerald-400',
                          inkStatus.tone === 'amber' && 'text-amber-400',
                          inkStatus.tone === 'red' && 'text-red-400'
                        )}
                      >
                        {Math.round(stencil.inkCoveragePct)}% tinta ·{' '}
                        {inkStatus.label}
                      </span>
                    </>
                  ) : null}
                </div>
              ) : null}
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-1 min-[375px]:gap-1.5 sm:gap-2">
            <button
              type="button"
              onClick={onOpenSac}
              aria-label="Suporte e verificação de pagamento"
              className="otzi-pressable otzi-hover-surface inline-flex h-8 w-8 items-center justify-center gap-1.5 rounded-full border border-white/[0.08] bg-white/[0.03] text-[11px] font-medium text-stone-300 sm:h-9 sm:w-auto sm:px-3"
            >
              <Headset className="h-3.5 w-3.5 text-stone-400" />
              <span className="hidden sm:inline">SAC</span>
            </button>

            <button
              type="button"
              onClick={onOpenAuth}
              aria-label={user ? `Conta ${firstName}` : 'Entrar ou criar conta'}
              className="otzi-pressable otzi-hover-surface inline-flex h-8 w-8 items-center justify-center gap-1.5 rounded-full border border-white/[0.08] bg-white/[0.03] text-[11px] font-semibold text-stone-200 sm:h-9 sm:w-auto sm:px-3"
            >
              <UserIcon className="h-3.5 w-3.5 text-stone-400" />
              <span className="hidden sm:inline">
                {user ? firstName : 'Entrar'}
              </span>
            </button>

            <button
              type="button"
              onClick={() => onOpenPaywall()}
              aria-label={`Plano ${planTier}`}
              className="otzi-pressable inline-flex h-8 items-center gap-1 rounded-full border border-orange-500/45 bg-[#1b130e] px-2.5 text-[10.5px] font-bold uppercase tracking-wider text-orange-300 sm:h-9 sm:gap-1.5 sm:px-3 sm:text-[11px]"
            >
              {planTier === 'pro' ? (
                <Crown className="h-3.5 w-3.5 text-orange-400" />
              ) : (
                <Sparkles className="h-3.5 w-3.5 text-orange-400" />
              )}
              <span>{planTier.toUpperCase()}</span>
            </button>
          </div>
        </div>
      </header>

      {/* Main Split Workbench */}
      <div className="flex min-h-0 flex-1 flex-col lg:grid lg:grid-cols-[minmax(0,1fr)_395px]">
        {/* Left/Center Lightbox Canvas Stage */}
        <section className="flex min-h-[175px] flex-1 flex-col gap-1.5 p-2 min-[375px]:p-2.5 sm:p-4">
          {error ? (
            <div
              role="alert"
              className="rounded-xl border border-red-600/50 bg-red-950/60 px-3.5 py-1.5 text-xs font-medium text-red-200"
            >
              {error}
            </div>
          ) : null}

          {inkStatus?.warningMessage ? (
            <div className="rounded-xl border border-amber-500/35 bg-amber-950/40 px-3.5 py-1.5 text-[11px] text-amber-200">
              {inkStatus.warningMessage}
            </div>
          ) : null}

          <StencilCanvas
            originalUrl={originalUrl}
            stencil={stencil}
            loading={loading}
            aiExtracting={aiExtracting}
            aiTask={aiTask}
            isDemo={isDemo}
            surface={surface}
            zoomed={zoomed}
            compareMode={compareMode}
            eraserActive={eraserActive}
            eraserTipMm={eraserTipMm}
            committedStrokes={params.eraseStrokes}
            onCommitStroke={handleCommitEraseStroke}
            onOpenPaywall={onOpenPaywall}
          />

          {/* Canvas Viewing Controls (Compact single row HUD: 0ms GPU modes + Compare + Zoom) */}
          <div className="flex items-center justify-between gap-1 overflow-x-auto no-scrollbar rounded-xl border border-white/[0.08] bg-[#0e0c10] px-1.5 py-1 min-[375px]:px-2">
            <div className="flex shrink-0 items-center gap-1">
              <button
                type="button"
                disabled={!stencil}
                onClick={() => setCompareMode((v) => !v)}
                aria-pressed={compareMode}
                className={clsx(
                  'otzi-pressable inline-flex min-h-[30px] items-center gap-1.5 whitespace-nowrap rounded-lg border px-1.5 text-[10.5px] font-semibold transition-colors min-[375px]:px-2.5 min-[375px]:text-[11px]',
                  compareMode
                    ? 'border-orange-500/60 bg-orange-600/20 text-orange-300'
                    : 'border-white/[0.08] bg-white/[0.03] text-stone-300'
                )}
              >
                <SplitSquareHorizontal className="h-3.5 w-3.5" />
                <span>Antes/Depois</span>
              </button>

              <button
                type="button"
                disabled={!stencil || compareMode}
                onClick={() => setZoomed((v) => !v)}
                aria-pressed={zoomed}
                aria-label={zoomed ? 'Reduzir zoom' : 'Ampliar decalque'}
                className={clsx(
                  'otzi-pressable inline-flex min-h-[30px] items-center gap-1 whitespace-nowrap rounded-lg border px-1.5 text-[10.5px] font-semibold transition-colors disabled:opacity-45 min-[375px]:px-2.5 min-[375px]:text-[11px]',
                  zoomed
                    ? 'border-orange-500/60 bg-orange-600/20 text-orange-300'
                    : 'border-white/[0.08] bg-white/[0.03] text-stone-300'
                )}
              >
                {zoomed ? (
                  <ZoomOut className="h-3.5 w-3.5" />
                ) : (
                  <ZoomIn className="h-3.5 w-3.5" />
                )}
                <span className="tabular-nums">{zoomed ? '1,6×' : '1×'}</span>
              </button>

              {onOpenCrop ? (
                <button
                  type="button"
                  disabled={loading || !stencil}
                  onClick={onOpenCrop}
                  aria-label="Recortar foto livremente"
                  className="otzi-pressable otzi-hover-surface inline-flex min-h-[30px] items-center gap-1 whitespace-nowrap rounded-lg border border-white/[0.08] bg-white/[0.03] px-1.5 text-[10.5px] font-semibold text-stone-200 transition-colors disabled:opacity-45 min-[375px]:px-2.5 min-[375px]:text-[11px]"
                >
                  <Crop className="h-3.5 w-3.5 text-orange-400" />
                  <span>Recortar</span>
                </button>
              ) : null}
            </div>

            {/* Paper / Carbon / Darkroom Surface Simulator */}
            <div
              role="group"
              aria-label="Simulador de papel"
              className="flex shrink-0 items-center rounded-lg border border-white/[0.07] bg-black/40 p-0.5 text-[10px] font-semibold min-[375px]:text-[10.5px]"
            >
              {(
                [
                  { id: 'paper', label: 'Papel' },
                  { id: 'carbon', label: 'Carbono Roxo' },
                  { id: 'darkroom', label: 'Dark' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setSurface(opt.id)}
                  className={clsx(
                    'otzi-pressable whitespace-nowrap rounded-md px-1.5 py-0.5 transition-colors min-[375px]:px-2.5',
                    surface === opt.id
                      ? 'bg-[#221d26] text-[#faf7f2]'
                      : 'text-stone-400'
                  )}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>
        </section>

        {/* Right / Bottom Inspector Rail */}
        <aside className="flex shrink-0 flex-col border-t border-white/[0.08] bg-[#0b0a0d] lg:min-h-0 lg:border-l lg:border-t-0">
          {/* 1-Tap AI Actions: Compact bar */}
          <div className="border-b border-white/[0.06] px-3 py-1.5 min-[375px]:px-3.5">
            {stencil?.aiExtracted ? (
              <div
                className={clsx(
                  'flex items-center justify-between gap-2 rounded-xl border px-2.5 py-1.5',
                  stencil.aiFallback
                    ? 'border-amber-500/40 bg-amber-950/30'
                    : 'border-orange-500/35 bg-orange-950/25'
                )}
              >
                <div
                  title={
                    stencil.aiFallback
                      ? 'A cota da IA generativa retornou 429 (limite atingido) e foi aplicado isolamento semântico local.'
                      : undefined
                  }
                  className={clsx(
                    'flex min-w-0 items-center gap-1.5 text-xs font-semibold',
                    stencil.aiFallback ? 'text-amber-200' : 'text-orange-200'
                  )}
                >
                  {stencil.aiFallback ? (
                    <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-400" />
                  ) : (
                    <Sparkles className="h-3.5 w-3.5 shrink-0 text-orange-400" />
                  )}
                  <span className="truncate">
                    {stencil.aiFallback
                      ? 'Isolamento local (cota IA atingida)'
                      : stencil.bgRemoved
                        ? stencil.hdExtracted
                          ? 'Fundo removido (IA HD)'
                          : 'Fundo removido (IA)'
                        : stencil.hdExtracted
                          ? 'Arte isolada em HD Pro'
                          : 'Tatuagem isolada da pele'}
                  </span>
                </div>
                <button
                  type="button"
                  disabled={loading}
                  onClick={onUseOriginal}
                  className="otzi-pressable shrink-0 rounded-lg border border-white/15 bg-black/40 px-2 py-0.5 text-[10.5px] font-semibold text-stone-200"
                >
                  Ver original
                </button>
              </div>
            ) : (
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  disabled={loading || !stencil}
                  onClick={onExtractAI}
                  aria-label="Extrair arte da pele com IA"
                  className="otzi-pressable flex min-w-0 flex-1 items-center justify-between gap-1.5 rounded-lg border border-orange-500/45 bg-gradient-to-r from-[#22150e] to-[#171115] px-2.5 py-1.5 text-left disabled:opacity-50"
                >
                  <span className="flex min-w-0 items-center gap-1.5 text-xs font-semibold text-[#faf7f2]">
                    <Wand2 className="h-3.5 w-3.5 shrink-0 text-orange-400" />
                    <span className="truncate">
                      {hasAiCache
                        ? 'Reabrir extração IA'
                        : planTier === 'pro'
                          ? 'Extrair da pele (IA HD)'
                          : 'Extrair da pele (IA)'}
                    </span>
                  </span>
                  <span className="shrink-0 rounded bg-orange-600/25 px-1 py-0.2 text-[9px] font-bold uppercase tracking-wider text-orange-300">
                    {planTier === 'pro' ? 'HD' : 'IA'}
                  </span>
                </button>

                {onRemoveBgAI ? (
                  <button
                    type="button"
                    disabled={loading || !stencil}
                    onClick={onRemoveBgAI}
                    aria-label="Remover fundo com IA"
                    className="otzi-pressable otzi-hover-surface inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-lg border border-white/[0.12] bg-white/[0.04] px-2.5 py-1.5 text-xs font-semibold text-stone-200 disabled:opacity-50"
                  >
                    <Scissors className="h-3.5 w-3.5 text-orange-400" />
                    <span>{hasBgCache ? 'Sem fundo' : 'Fundo IA'}</span>
                  </button>
                ) : null}

                {user && plan ? (
                  <span
                    title={
                      plan.quotaWindow === 'lifetime' || planTier === 'demo'
                        ? `${plan.aiRemainingPeriod ?? plan.aiRemainingToday} de ${plan.entitlements.monthlyAiQuota ?? 2} créditos de IA restantes`
                        : `${plan.aiRemainingPeriod ?? plan.aiRemainingToday} de ${plan.entitlements.monthlyAiQuota ?? 60} créditos de IA restantes no mês`
                    }
                    className="hidden min-[360px]:inline-flex shrink-0 items-center rounded-md border border-white/[0.08] bg-white/[0.02] px-1.5 py-1 text-[10px] tabular-nums text-stone-400 whitespace-nowrap"
                  >
                    IA:{' '}
                    <strong className="text-stone-200 font-semibold ml-0.5">
                      {plan.aiRemainingPeriod ?? plan.aiRemainingToday}
                    </strong>
                    /
                    {plan.quotaWindow === 'lifetime' || planTier === 'demo'
                      ? (plan.entitlements.monthlyAiQuota ?? 2)
                      : (plan.entitlements.monthlyAiQuota ?? 60)}
                  </span>
                ) : null}
              </div>
            )}
          </div>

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
                  onClick={() => {
                    if (tab.id === 'eraser') setCompareMode(false);
                    setActiveTab(tab.id);
                  }}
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
                        onClick={() => setMode(style.id)}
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

                {/* Style Threshold Slider - directly juxtaposed */}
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
                    onChange={(e) => setSliderDraft(Number(e.target.value))}
                    onPointerUp={() => onCommitThreshold(sliderDraft)}
                    onKeyUp={() => onCommitThreshold(sliderDraft)}
                    className="h-1.5 w-full cursor-pointer accent-orange-500"
                  />
                </div>

                {isDemo ? (
                  <p className="text-center text-[10px] text-stone-500">
                    {STUDIO_STYLES.length} estilos liberados para prévia com
                    marca d&apos;água · Assine para baixar o PNG limpo.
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
                    disabled={loading || !stencil || !onRemoveBgAI}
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
                    onChange={(e) => setEraserTipMm(Number(e.target.value))}
                    className="h-2 w-full cursor-pointer accent-orange-500"
                  />
                  <div className="mt-2.5 grid grid-cols-2 gap-1.5 min-[375px]:grid-cols-4">
                    {ERASER_TIP_PRESETS_MM.map((mm) => (
                      <button
                        key={mm}
                        type="button"
                        onClick={() => setEraserTipMm(mm)}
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
                    onClick={handleUndoErase}
                    className="otzi-pressable inline-flex min-h-[40px] items-center justify-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.04] px-3 text-xs font-semibold text-stone-200 disabled:opacity-40"
                  >
                    <Undo2 className="h-3.5 w-3.5" />
                    <span>Desfazer</span>
                  </button>
                  <button
                    type="button"
                    disabled={params.eraseStrokes.length === 0}
                    onClick={handleClearErase}
                    className="otzi-pressable inline-flex min-h-[40px] items-center justify-center gap-1.5 rounded-xl border border-red-500/35 bg-red-950/25 px-3 text-xs font-semibold text-red-200 disabled:opacity-40"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    <span>Limpar</span>
                  </button>
                </div>
              </div>
            )}
          </div>

          {/* Primary Export Bar: Compartilhar & Baixar PNG */}
          <div className="safe-bottom border-t border-white/[0.08] bg-[#0d0c10] px-3 py-2 min-[375px]:px-3.5">
            <div className="grid grid-cols-2 gap-2 min-[375px]:gap-2.5">
              <button
                type="button"
                disabled={loading || !stencil || exporting !== null}
                onClick={() => void handleShare()}
                aria-label="Compartilhar imagem refinada"
                className="otzi-pressable otzi-hover-surface inline-flex min-h-[42px] items-center justify-center gap-1.5 whitespace-nowrap rounded-xl border border-white/[0.12] bg-white/[0.05] px-3 py-1.5 text-xs font-semibold text-[#faf7f2] disabled:opacity-50 min-[375px]:min-h-[44px] min-[375px]:text-sm"
              >
                <Share2 className="h-4 w-4 shrink-0 text-orange-400" />
                <span>Compartilhar</span>
              </button>

              <button
                type="button"
                disabled={loading || !stencil || exporting !== null}
                onClick={handleDownload}
                aria-label="Baixar imagem PNG"
                className="otzi-pressable otzi-hover-lift inline-flex min-h-[42px] items-center justify-center gap-1.5 whitespace-nowrap rounded-xl bg-[#ea580c] px-3 py-1.5 text-xs font-semibold text-white shadow-[0_6px_20px_-6px_rgba(234,88,12,0.8)] disabled:opacity-50 min-[375px]:min-h-[44px] min-[375px]:text-sm"
              >
                <Download className="h-4 w-4 shrink-0" />
                <span>Baixar PNG</span>
              </button>
            </div>
          </div>
        </aside>
      </div>
    </div>
  );
}
