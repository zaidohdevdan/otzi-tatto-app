import { useEffect, useState } from 'react';
import {
  Crop,
  Download,
  Share2,
  SplitSquareHorizontal,
  ZoomIn,
  ZoomOut,
} from 'lucide-react';
import { toast } from 'sonner';
import clsx from 'clsx';
import { DEFAULT_ERASER_TIP_MM } from '@/lib/eraserGeometry';
import {
  downloadStencilBlob,
  shareStencilBlob,
  StencilExportError,
} from '@/lib/stencilExport';
import { classifyInkCoverage } from '@/lib/stencilMetrics';
import {
  AuthUser,
  CanvasSurface,
  EraseStroke,
  PlanStatus,
  PlanTier,
  StencilMode,
  StencilParams,
  StencilResult,
} from '@/lib/types';
import { StencilCanvas } from './StencilCanvas';
import { StudioAiActionBar } from './StudioAiActionBar';
import { StudioControls } from './StudioControls';
import { StudioHeader } from './StudioHeader';
import { STUDIO_STYLES } from './studioStyles';
import { StudioTab, useStudioShortcuts } from './useStudioShortcuts';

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
  const [activeTab, setActiveTab] = useState<StudioTab>('refine');
  const [surface, setSurface] = useState<CanvasSurface>('paper');
  const [zoomed, setZoomed] = useState(false);
  const [compareMode, setCompareMode] = useState(false);
  const [eraserTipMm, setEraserTipMm] = useState(DEFAULT_ERASER_TIP_MM);
  const [sliderDraft, setSliderDraft] = useState(params.threshold);
  const [exporting, setExporting] = useState<'share' | 'download' | null>(null);

  useEffect(() => {
    setSliderDraft(params.threshold);
  }, [params.threshold]);

  useStudioShortcuts({
    params,
    stencil,
    onChangeParams,
    setCompareMode,
    setActiveTab,
  });

  const eraserActive = activeTab === 'eraser' && !compareMode;
  const activeStyle =
    STUDIO_STYLES.find((s) => s.id === params.mode) ?? STUDIO_STYLES[0];

  const inkStatus =
    activeStyle.showsInkWarning && stencil?.inkCoveragePct !== undefined
      ? classifyInkCoverage(stencil.inkCoveragePct)
      : null;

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

  return (
    <div className="flex h-[100dvh] flex-col overflow-hidden bg-[#070607] text-[#faf7f2]">
      <StudioHeader
        headerTitle={activeStyle.headerTitle}
        stencil={stencil}
        scalePct={params.scalePct}
        inkStatus={inkStatus}
        planTier={planTier}
        user={user}
        onRetake={onRetake}
        onOpenSac={onOpenSac}
        onOpenAuth={onOpenAuth}
        onOpenPaywall={onOpenPaywall}
      />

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
          <StudioAiActionBar
            stencil={stencil}
            loading={loading}
            aiExtracting={aiExtracting}
            hasAiCache={hasAiCache}
            hasBgCache={hasBgCache}
            planTier={planTier}
            plan={plan}
            user={user}
            onExtractAI={onExtractAI}
            onRemoveBgAI={onRemoveBgAI}
            onUseOriginal={onUseOriginal}
          />

          <StudioControls
            activeTab={activeTab}
            activeStyle={activeStyle}
            params={params}
            stencil={stencil}
            loading={loading}
            aiExtracting={aiExtracting}
            isDemo={isDemo}
            sliderDraft={sliderDraft}
            eraserTipMm={eraserTipMm}
            onSelectTab={(tab) => {
              if (tab === 'eraser') setCompareMode(false);
              setActiveTab(tab);
            }}
            onSelectMode={setMode}
            onSliderDraftChange={setSliderDraft}
            onCommitThreshold={onCommitThreshold}
            onChangeParams={onChangeParams}
            onRemoveBgAI={onRemoveBgAI}
            onUseOriginal={onUseOriginal}
            onOpenCrop={onOpenCrop}
            onEraserTipChange={setEraserTipMm}
            onUndoErase={handleUndoErase}
            onClearErase={handleClearErase}
          />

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
