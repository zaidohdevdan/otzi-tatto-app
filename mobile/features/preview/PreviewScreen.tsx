import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  GestureResponderEvent,
  Image,
  LayoutChangeEvent,
  Pressable,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import Slider from '@react-native-community/slider';
import Svg, { Circle, Path } from 'react-native-svg';
import {
  Check,
  CircleDot,
  Contrast,
  Crop,
  Download,
  Eraser,
  FlipHorizontal2,
  Grip,
  Layers,
  Lock,
  Palette,
  PenTool,
  Printer,
  RotateCcw,
  RotateCw,
  Share2,
  Sparkles,
  Trash2,
  Undo2,
} from 'lucide-react-native';
import { Badge, Button, StudioBackdrop, Text } from '@/components/ui';
import {
  computeContainedImageRect,
  DEFAULT_ERASER_TIP_MM,
  ERASER_TIP_PRESETS_MM,
  ERASER_TIP_STEP_MM,
  MAX_ERASER_TIP_MM,
  MAX_STROKE_POINTS,
  MIN_ERASER_TIP_MM,
  normalizedRadiusToScreenPx,
  shouldAppendErasePoint,
  strokeToSvgPath,
  tipMmToNormalizedRadius,
  touchToNormalizedPoint,
} from '@/lib/eraserGeometry';
import {
  downloadStencilImage,
  shareStencilImage,
  StencilExportError,
} from '@/lib/stencilExport';
import {
  classifyInkCoverage,
  computePhysicalSizeCm,
  formatCm,
  formatSizeCm,
  getPhysicalWidthPresetsCm,
  maxPrintableWidthCm,
  widthCmToScalePct,
} from '@/lib/stencilMetrics';
import {
  CropRect,
  EraseStroke,
  PlanTier,
  PrinterWidthMm,
  RotateDeg,
  StencilMode,
  StencilParams,
  StencilResult,
  StrokeWidth,
} from '@/lib/types';
import { cn } from '@/lib/utils';

export interface PreviewScreenProps {
  stencil: StencilResult | null;
  params: StencilParams;
  loading: boolean;
  aiExtracting?: boolean;
  hasAiCache?: boolean;
  planTier?: PlanTier;
  error: string | null;
  onChangeParams: (next: StencilParams) => void;
  onCommitThreshold: (threshold: number) => void;
  onExtractAI?: () => void;
  onUseOriginal?: () => void;
  onOpenPaywall?: (reason?: string) => void;
  onRetake: () => void;
  onPrint: () => void;
}

interface StudioStyleOption {
  id: StencilMode;
  label: string;
  headerTitle: string;
  subtitle: string;
  sliderLabel: string;
  a11yLabel: string;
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
    a11yLabel: 'Refino Realismo P&B',
    supportsStroke: false,
    showsInkWarning: false,
    renderIcon: (active) => (
      <Contrast size={15} color={active ? '#fb923c' : '#a1a1aa'} />
    ),
  },
  {
    id: 'color_realism',
    label: 'Realismo Colorido',
    headerTitle: 'REALISMO COLORIDO',
    subtitle: 'Flash colorido',
    sliderLabel: 'Contraste e vivacidade',
    a11yLabel: 'Refino Realismo Colorido',
    supportsStroke: false,
    showsInkWarning: false,
    renderIcon: (active) => (
      <Palette size={15} color={active ? '#fb923c' : '#a1a1aa'} />
    ),
  },
  {
    id: 'stipple',
    label: 'Pontilhado',
    headerTitle: 'PONTILHADO',
    subtitle: 'Rastelado pro',
    sliderLabel: 'Densidade do pontilhado',
    a11yLabel: 'Refino Pontilhado',
    supportsStroke: true,
    showsInkWarning: true,
    renderIcon: (active) => (
      <Grip size={15} color={active ? '#fb923c' : '#a1a1aa'} />
    ),
  },
  {
    id: 'studio_line',
    label: 'Lineart',
    headerTitle: 'LINEART',
    subtitle: 'Traço limpo',
    sliderLabel: 'Detalhe do traço',
    a11yLabel: 'Refino Lineart',
    supportsStroke: true,
    showsInkWarning: true,
    renderIcon: (active) => (
      <PenTool size={15} color={active ? '#fb923c' : '#a1a1aa'} />
    ),
  },
  {
    id: 'blackwork',
    label: 'Blackwork',
    headerTitle: 'BLACKWORK',
    subtitle: 'Preto sólido',
    sliderLabel: 'Peso do preto',
    a11yLabel: 'Refino Blackwork',
    supportsStroke: true,
    showsInkWarning: false,
    renderIcon: (active) => (
      <Layers size={15} color={active ? '#fb923c' : '#a1a1aa'} />
    ),
  },
  {
    id: 'dotwork',
    label: 'Dotwork',
    headerTitle: 'DOTWORK',
    subtitle: 'Fineline leve',
    sliderLabel: 'Leveza dos pontos',
    a11yLabel: 'Refino Dotwork',
    supportsStroke: true,
    showsInkWarning: true,
    renderIcon: (active) => (
      <CircleDot size={15} color={active ? '#fb923c' : '#a1a1aa'} />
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

export function PreviewScreen({
  stencil,
  params,
  loading,
  aiExtracting = false,
  hasAiCache = false,
  planTier = 'demo',
  error,
  onChangeParams,
  onCommitThreshold,
  onExtractAI,
  onUseOriginal,
  onOpenPaywall,
  onRetake,
  onPrint,
}: PreviewScreenProps) {
  const isDemo = planTier === 'demo' || Boolean(stencil?.locked);
  const [activeTab, setActiveTab] = useState<'refine' | 'adjust'>('refine');
  const [eraserActive, setEraserActive] = useState(false);
  const [eraserTipMm, setEraserTipMm] = useState(DEFAULT_ERASER_TIP_MM);
  const [calibratingTip, setCalibratingTip] = useState(false);
  const [canvasSize, setCanvasSize] = useState({ width: 0, height: 0 });
  const [activeStroke, setActiveStroke] = useState<EraseStroke | null>(null);
  const [pendingStrokes, setPendingStrokes] = useState<EraseStroke[]>([]);
  const [cursorPos, setCursorPos] = useState<{ x: number; y: number } | null>(
    null
  );
  const activeStrokeRef = useRef<EraseStroke | null>(null);
  const [exporting, setExporting] = useState<'share' | 'download' | null>(null);
  const [exportFeedback, setExportFeedback] = useState<{
    type: 'success' | 'error';
    message: string;
  } | null>(null);

  useEffect(() => {
    if (!loading) {
      setPendingStrokes([]);
    }
  }, [loading, stencil?.previewUri]);

  const currentMode: StencilMode = params.mode ?? 'studio_line';
  const activeStyle =
    STUDIO_STYLES.find((s) => s.id === currentMode) ?? STUDIO_STYLES[3];
  const currentRotate: RotateDeg = params.rotateDeg ?? 0;
  const currentScale = params.scalePct ?? 100;
  const currentStroke: StrokeWidth = params.strokeWidth ?? 0;
  const currentMirror = params.mirror ?? false;
  const eraseCount = params.eraseStrokes?.length ?? 0;

  const imageRect = useMemo(
    () =>
      stencil
        ? computeContainedImageRect(
            canvasSize.width,
            canvasSize.height,
            stencil.widthPx,
            stencil.heightPx
          )
        : { x: 0, y: 0, width: 0, height: 0 },
    [canvasSize.width, canvasSize.height, stencil]
  );

  const normalizedTipRadius = tipMmToNormalizedRadius(
    eraserTipMm,
    params.printerWidthMm
  );
  const tipScreenRadiusPx = normalizedRadiusToScreenPx(
    normalizedTipRadius,
    imageRect
  );
  const dotPreviewDiameter =
    4 +
    ((eraserTipMm - MIN_ERASER_TIP_MM) /
      (MAX_ERASER_TIP_MM - MIN_ERASER_TIP_MM)) *
      18;
  const overlayStrokes = useMemo(
    () =>
      activeStroke ? [...pendingStrokes, activeStroke] : [...pendingStrokes],
    [activeStroke, pendingStrokes]
  );

  const physicalSize = stencil
    ? computePhysicalSizeCm(stencil.widthPx, stencil.heightPx, currentScale)
    : null;
  const inkStatus =
    activeStyle.showsInkWarning && stencil?.inkCoveragePct !== undefined
      ? classifyInkCoverage(stencil.inkCoveragePct)
      : null;
  const widthPresetsCm = getPhysicalWidthPresetsCm(params.printerWidthMm);
  const currentWidthCm =
    (maxPrintableWidthCm(params.printerWidthMm) * currentScale) / 100;

  const toggleInvert = () => {
    onChangeParams({ ...params, invert: !params.invert });
  };

  const setMode = (mode: StencilMode) => {
    if (isDemo && mode !== 'studio_line') {
      onOpenPaywall?.(
        'Assine o plano Plus ou Pro para liberar todos os 6 estilos de estúdio.'
      );
      return;
    }
    if (currentMode !== mode) {
      onChangeParams({ ...params, mode });
    }
  };

  const rotateClockwise = () => {
    const next = ((currentRotate + 90) % 360) as RotateDeg;
    onChangeParams({ ...params, rotateDeg: next });
  };

  const setScalePct = (scalePct: number) => {
    if (currentScale !== scalePct) {
      onChangeParams({ ...params, scalePct });
    }
  };

  const stepWidthCm = (deltaCm: number) => {
    const nextPct = widthCmToScalePct(
      currentWidthCm + deltaCm,
      params.printerWidthMm
    );
    setScalePct(nextPct);
  };

  const setStrokeWidth = (strokeWidth: StrokeWidth) => {
    if (currentStroke !== strokeWidth) {
      onChangeParams({ ...params, strokeWidth });
    }
  };

  const setCrop = (crop: CropRect | null) => {
    if (!cropsMatch(params.crop, crop)) {
      onChangeParams({ ...params, crop });
    }
  };

  const setPrinterWidth = (printerWidthMm: PrinterWidthMm) => {
    if (params.printerWidthMm !== printerWidthMm) {
      onChangeParams({ ...params, printerWidthMm });
    }
  };

  const toggleMirror = () => {
    onChangeParams({ ...params, mirror: !currentMirror });
  };

  const selectTab = (tab: 'refine' | 'adjust') => {
    setActiveTab(tab);
    if (tab !== 'adjust') {
      setEraserActive(false);
      setCalibratingTip(false);
    }
  };

  const handleCanvasLayout = (e: LayoutChangeEvent) => {
    const { width, height } = e.nativeEvent.layout;
    setCanvasSize((prev) =>
      prev.width === width && prev.height === height ? prev : { width, height }
    );
  };

  const snapTipMm = (raw: number) =>
    Math.min(
      MAX_ERASER_TIP_MM,
      Math.max(MIN_ERASER_TIP_MM, Math.round(raw * 2) / 2)
    );

  const handleUndoErase = () => {
    const existing = params.eraseStrokes ?? [];
    if (existing.length === 0) return;
    setPendingStrokes([]);
    onChangeParams({ ...params, eraseStrokes: existing.slice(0, -1) });
  };

  const handleClearErase = () => {
    if (
      (params.eraseStrokes?.length ?? 0) === 0 &&
      pendingStrokes.length === 0
    ) {
      return;
    }
    activeStrokeRef.current = null;
    setActiveStroke(null);
    setPendingStrokes([]);
    onChangeParams({ ...params, eraseStrokes: [] });
  };

  const handleEraserGrant = (e: GestureResponderEvent) => {
    if (!eraserActive || !stencil) return;
    const { locationX, locationY } = e.nativeEvent;
    setCursorPos({ x: locationX, y: locationY });
    const pt = touchToNormalizedPoint(
      locationX,
      locationY,
      imageRect,
      tipScreenRadiusPx
    );
    if (!pt) {
      activeStrokeRef.current = null;
      setActiveStroke(null);
      return;
    }
    const nextStroke: EraseStroke = {
      radius: normalizedTipRadius,
      points: [pt],
    };
    activeStrokeRef.current = nextStroke;
    setActiveStroke(nextStroke);
  };

  const handleEraserMove = (e: GestureResponderEvent) => {
    if (!eraserActive || !stencil) return;
    const { locationX, locationY } = e.nativeEvent;
    setCursorPos({ x: locationX, y: locationY });
    const pt = touchToNormalizedPoint(
      locationX,
      locationY,
      imageRect,
      tipScreenRadiusPx
    );
    if (!pt) return;

    const cur = activeStrokeRef.current;
    if (!cur) {
      const started: EraseStroke = {
        radius: normalizedTipRadius,
        points: [pt],
      };
      activeStrokeRef.current = started;
      setActiveStroke(started);
      return;
    }
    if (cur.points.length >= MAX_STROKE_POINTS) return;
    const lastPt = cur.points[cur.points.length - 1];
    if (!shouldAppendErasePoint(lastPt, pt)) return;

    const updated: EraseStroke = {
      ...cur,
      points: [...cur.points, pt],
    };
    activeStrokeRef.current = updated;
    setActiveStroke(updated);
  };

  const handleEraserRelease = () => {
    const finished = activeStrokeRef.current;
    activeStrokeRef.current = null;
    setActiveStroke(null);
    setCursorPos(null);
    if (finished && finished.points.length > 0) {
      const existing = params.eraseStrokes ?? [];
      setPendingStrokes((prev) => [...prev, finished]);
      onChangeParams({ ...params, eraseStrokes: [...existing, finished] });
    }
  };

  const handleEraserTerminate = () => {
    activeStrokeRef.current = null;
    setActiveStroke(null);
    setCursorPos(null);
  };

  const handleShare = async () => {
    if (!stencil) return;
    if (isDemo) {
      onOpenPaywall?.(
        "Assine o plano Plus ou Pro para salvar e imprimir sem marca d'água."
      );
      return;
    }
    setExportFeedback(null);
    setExporting('share');
    try {
      await shareStencilImage(stencil.previewUri, stencil.jobId);
    } catch (err: unknown) {
      setExportFeedback({
        type: 'error',
        message:
          err instanceof StencilExportError
            ? err.message
            : 'Não foi possível compartilhar a arte.',
      });
    } finally {
      setExporting(null);
    }
  };

  const handleDownload = async () => {
    if (!stencil) return;
    if (isDemo) {
      onOpenPaywall?.(
        "Assine o plano Plus ou Pro para salvar e imprimir sem marca d'água."
      );
      return;
    }
    setExportFeedback(null);
    setExporting('download');
    try {
      const outcome = await downloadStencilImage(
        stencil.previewUri,
        stencil.jobId
      );
      if (outcome === 'saved') {
        setExportFeedback({
          type: 'success',
          message: 'Arte salva na galeria.',
        });
      }
    } catch (err: unknown) {
      setExportFeedback({
        type: 'error',
        message:
          err instanceof StencilExportError
            ? err.message
            : 'Não foi possível salvar a arte na galeria.',
      });
    } finally {
      setExporting(null);
    }
  };

  const handlePrint = () => {
    if (isDemo) {
      onOpenPaywall?.(
        "Assine o plano Plus ou Pro para salvar e imprimir sem marca d'água."
      );
      return;
    }
    onPrint();
  };

  const displayError =
    error ?? (exportFeedback?.type === 'error' ? exportFeedback.message : null);

  return (
    <SafeAreaView className="flex-1 bg-[#070709] px-5 pb-5 pt-2.5">
      <StudioBackdrop variant="subtle" />

      {/* Studio Header */}
      <View className="mb-2.5 flex-row items-center justify-between">
        <View className="flex-1 pr-2">
          <View className="mb-0.5 flex-row items-center gap-1.5">
            <View className="h-1.5 w-1.5 rounded-full bg-orange-500" />
            <Text className="font-sans-semibold text-[10px] uppercase tracking-[2px] text-zinc-400">
              ESTÚDIO DE REFINO
            </Text>
          </View>
          <Text variant="display" className="text-3xl leading-none">
            {activeStyle.headerTitle}
          </Text>
          <View className="mt-1 h-[2px] w-8 rounded-full bg-orange-500" />
          {stencil ? (
            <View className="mt-1.5 flex-row flex-wrap items-center gap-1.5">
              <Text variant="caption" className="text-zinc-300">
                {physicalSize
                  ? `${formatSizeCm(physicalSize.widthCm, physicalSize.heightCm)} · `
                  : ''}
                {stencil.processingMs} ms
              </Text>
              {inkStatus && stencil.inkCoveragePct !== undefined ? (
                <Badge
                  variant={inkStatus.variant}
                  label={`${Math.round(stencil.inkCoveragePct)}% tinta · ${inkStatus.label}`}
                  className="px-2 py-0.5"
                />
              ) : null}
              {stencil.aiExtracted ? (
                <Badge
                  variant="accent"
                  label={
                    stencil.hdExtracted
                      ? 'Arte isolada · IA HD Pro'
                      : 'Arte isolada · IA'
                  }
                  className="px-2 py-0.5"
                />
              ) : null}
            </View>
          ) : null}
        </View>

        {/* Paper width selector */}
        <View className="flex-row rounded-xl border border-zinc-800/90 bg-[#101015] p-1">
          {([58, 80] as const).map((mm) => {
            const active = params.printerWidthMm === mm;
            return (
              <Pressable
                key={mm}
                accessibilityRole="button"
                accessibilityLabel={`Largura ${mm} milímetros`}
                accessibilityState={{ selected: active }}
                onPress={() => setPrinterWidth(mm)}
                className={cn(
                  'min-h-[34px] justify-center rounded-lg border px-2.5 active:opacity-80',
                  active
                    ? 'border-orange-500/40 bg-[#18181f]'
                    : 'border-transparent bg-transparent'
                )}
              >
                <Text
                  className={cn(
                    'font-sans-semibold text-xs',
                    active ? 'text-[#faf7f2]' : 'text-zinc-400'
                  )}
                >
                  {mm}mm
                </Text>
              </Pressable>
            );
          })}
        </View>
      </View>

      {/* Hero White Studio Lightbox Canvas */}
      <View
        testID="stencil-canvas"
        onLayout={handleCanvasLayout}
        className={cn(
          'flex-1 overflow-hidden rounded-xl border bg-white',
          eraserActive ? 'border-orange-500/80' : 'border-zinc-700/80'
        )}
      >
        {stencil?.previewUri ? (
          <Image
            source={{ uri: stencil.previewUri }}
            resizeMode="contain"
            className="h-full w-full"
            accessibilityLabel="Pré-visualização da arte refinada em fundo branco"
          />
        ) : null}

        {stencil &&
        imageRect.width > 0 &&
        (eraserActive || overlayStrokes.length > 0) ? (
          <Svg
            pointerEvents="none"
            width={canvasSize.width}
            height={canvasSize.height}
            style={{ position: 'absolute', left: 0, top: 0 }}
          >
            {overlayStrokes.map((stroke, idx) => {
              const rPx = normalizedRadiusToScreenPx(stroke.radius, imageRect);
              if (stroke.points.length === 1) {
                const pt = stroke.points[0];
                return (
                  <Circle
                    key={`erase-${idx}`}
                    cx={imageRect.x + pt.x * imageRect.width}
                    cy={imageRect.y + pt.y * imageRect.height}
                    r={rPx}
                    fill="#ffffff"
                  />
                );
              }
              const d = strokeToSvgPath(stroke, imageRect);
              if (!d) return null;
              return (
                <Path
                  key={`erase-${idx}`}
                  d={d}
                  stroke="#ffffff"
                  strokeWidth={rPx * 2}
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  fill="none"
                />
              );
            })}

            {eraserActive && cursorPos ? (
              <Circle
                cx={cursorPos.x}
                cy={cursorPos.y}
                r={tipScreenRadiusPx}
                fill="rgba(255, 255, 255, 0.25)"
                stroke="#ea580c"
                strokeWidth={1.5}
              />
            ) : eraserActive && calibratingTip ? (
              <>
                <Circle
                  cx={imageRect.x + imageRect.width / 2}
                  cy={imageRect.y + imageRect.height / 2}
                  r={tipScreenRadiusPx}
                  fill="rgba(234, 88, 12, 0.16)"
                  stroke="#ea580c"
                  strokeWidth={1.5}
                  strokeDasharray={[4, 3]}
                />
                <Circle
                  cx={imageRect.x + imageRect.width / 2}
                  cy={imageRect.y + imageRect.height / 2}
                  r={2}
                  fill="#ea580c"
                />
              </>
            ) : null}
          </Svg>
        ) : null}

        {eraserActive && stencil?.previewUri ? (
          <View
            pointerEvents="none"
            className="absolute inset-x-0 top-2 items-center"
          >
            <View className="flex-row items-center gap-1.5 rounded-full border border-orange-500/40 bg-zinc-950/85 px-3 py-1">
              {loading ? (
                <ActivityIndicator size="small" color="#ea580c" />
              ) : null}
              <Text className="font-sans-medium text-[11px] text-white">
                {loading
                  ? 'Aplicando borracha…'
                  : calibratingTip
                    ? `Ponta: ${formatCm(eraserTipMm)} mm`
                    : 'Arraste na imagem para apagar'}
              </Text>
            </View>
          </View>
        ) : null}

        {eraserActive && stencil ? (
          <View
            testID="eraser-touch-layer"
            accessibilityLabel="Área de desenho da borracha"
            className="absolute inset-0"
            onStartShouldSetResponder={() => true}
            onMoveShouldSetResponder={() => true}
            onResponderTerminationRequest={() => false}
            onResponderGrant={handleEraserGrant}
            onResponderMove={handleEraserMove}
            onResponderRelease={handleEraserRelease}
            onResponderTerminate={handleEraserTerminate}
          />
        ) : null}

        {loading && !(eraserActive && stencil?.previewUri) ? (
          <View className="absolute inset-0 items-center justify-center bg-[#070709]/85 px-6">
            <ActivityIndicator size="large" color="#ea580c" />
            <Text className="mt-3 text-center font-sans-semibold text-base text-[#faf7f2]">
              {aiExtracting
                ? 'Isolando tatuagem da pele (IA)…'
                : 'Preparando refino…'}
            </Text>
            {aiExtracting ? (
              <Text className="mt-1 text-center font-sans text-xs text-zinc-400">
                Removendo pele, roupas e fundo para aplicar os 6 estilos
              </Text>
            ) : null}
          </View>
        ) : null}

        {isDemo && stencil?.previewUri && !eraserActive && !loading ? (
          <View className="absolute inset-x-0 bottom-2.5 items-center px-3">
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="Modo Demo imagem protegida, toque para liberar"
              onPress={() =>
                onOpenPaywall?.(
                  "Assine o plano Plus ou Pro para remover a marca d'água e liberar exportação."
                )
              }
              className="flex-row items-center gap-1.5 rounded-full border border-orange-500/60 bg-[#0d0c0e]/90 px-3 py-1.5 active:opacity-80"
            >
              <Lock size={12} color="#fb923c" />
              <Text className="font-sans-semibold text-[10px] text-orange-200">
                MODO DEMO · Imagem protegida — Toque para liberar
              </Text>
            </Pressable>
          </View>
        ) : null}

        {/* Corner Lightbox Registration Brackets */}
        <View
          pointerEvents="none"
          className="absolute left-2 top-2 h-3 w-3 border-l-2 border-t-2 border-zinc-900/25"
        />
        <View
          pointerEvents="none"
          className="absolute right-2 top-2 h-3 w-3 border-r-2 border-t-2 border-zinc-900/25"
        />
        <View
          pointerEvents="none"
          className="absolute bottom-2 left-2 h-3 w-3 border-b-2 border-l-2 border-zinc-900/25"
        />
        <View
          pointerEvents="none"
          className="absolute bottom-2 right-2 h-3 w-3 border-b-2 border-r-2 border-zinc-900/25"
        />
      </View>

      {/* Prominent 1-Tap Skin Extraction Pill */}
      {onExtractAI ? (
        <View className="mt-2.5">
          {stencil?.aiExtracted && onUseOriginal ? (
            <View className="flex-row items-center justify-between rounded-xl border border-emerald-700/50 bg-emerald-950/35 px-3 py-2">
              <View className="flex-row items-center gap-2">
                <Sparkles size={15} color="#34d399" />
                <Text className="font-sans-semibold text-xs text-emerald-200">
                  {stencil.hdExtracted
                    ? 'Arte isolada em HD Pro'
                    : 'Arte isolada da pele'}
                </Text>
              </View>
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Voltar para foto original sem IA"
                disabled={loading}
                onPress={onUseOriginal}
                className="rounded-lg border border-zinc-700/80 bg-[#101015] px-2.5 py-1 active:opacity-80 disabled:opacity-40"
              >
                <Text className="font-sans-semibold text-[11px] text-zinc-200">
                  Ver original
                </Text>
              </Pressable>
            </View>
          ) : (
            <View className="gap-1.5">
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Extrair arte da pele com IA"
                disabled={!stencil || loading}
                onPress={onExtractAI}
                className="flex-row items-center justify-between rounded-xl border border-orange-500/50 bg-[#18120e] px-3.5 py-2.5 active:opacity-80 disabled:opacity-40"
              >
                <View className="flex-1 flex-row items-center gap-2.5 pr-2">
                  <View className="h-7 w-7 items-center justify-center rounded-lg border border-orange-500/40 bg-orange-950/60">
                    <Sparkles size={15} color="#fb923c" />
                  </View>
                  <View className="flex-1">
                    <Text className="font-sans-semibold text-xs text-[#faf7f2]">
                      {planTier === 'pro'
                        ? 'Extrair arte da pele (IA HD Pro)'
                        : 'Extrair arte da pele (IA)'}
                    </Text>
                    <Text className="font-sans text-[10px] text-zinc-400">
                      {planTier === 'pro'
                        ? 'Reconstrução 2D HD · 3× superamostragem de estúdio'
                        : 'Remove pele, roupas e fundo no padrão estúdio'}
                    </Text>
                  </View>
                </View>
                <View className="rounded-md border border-orange-500/40 bg-orange-600/20 px-2.5 py-1">
                  <Text className="font-sans-bold text-[10px] uppercase tracking-wider text-orange-300">
                    {hasAiCache
                      ? 'Instantâneo'
                      : planTier === 'pro'
                        ? 'HD Pro'
                        : 'Isolar'}
                  </Text>
                </View>
              </Pressable>
              {planTier !== 'pro' && onOpenPaywall ? (
                <Pressable
                  accessibilityRole="button"
                  accessibilityLabel="Desbloquear IA HD no plano Pro"
                  onPress={() =>
                    onOpenPaywall(
                      'Extração HD Estúdio IA com 3× superamostragem e reconstrução 2D é exclusiva do plano Pro.'
                    )
                  }
                  className="self-end px-1 active:opacity-80"
                >
                  <Text className="font-sans-medium text-[11px] text-orange-300">
                    Desbloquear IA HD no plano Pro →
                  </Text>
                </Pressable>
              ) : null}
            </View>
          )}
        </View>
      ) : null}

      {displayError ? (
        <View
          accessible
          accessibilityRole="alert"
          className="mt-2.5 rounded-lg border border-red-700/60 bg-red-950/60 px-3.5 py-2"
        >
          <Text className="font-sans-medium text-xs text-red-300">
            {displayError}
          </Text>
        </View>
      ) : exportFeedback?.type === 'success' ? (
        <View
          accessible
          accessibilityRole="alert"
          className="mt-2.5 flex-row items-center gap-2 rounded-lg border border-emerald-700/60 bg-emerald-950/50 px-3.5 py-2"
        >
          <Check size={15} color="#34d399" />
          <Text className="font-sans-medium text-xs text-emerald-300">
            {exportFeedback.message}
          </Text>
        </View>
      ) : inkStatus?.warningMessage ? (
        <View
          accessible
          accessibilityRole="alert"
          className="mt-2.5 rounded-lg border border-amber-600/50 bg-amber-950/40 px-3.5 py-2"
        >
          <Text className="font-sans-medium text-xs text-amber-300">
            {inkStatus.warningMessage}
          </Text>
        </View>
      ) : null}

      {/* Studio Control Deck: Refino (6 styles) & Ajustes */}
      <View className="mt-2.5 rounded-xl border border-zinc-800/90 border-t-zinc-700/45 bg-[#101015]/95 px-3.5 py-3">
        {/* Tab Switcher */}
        <View className="mb-2.5 flex-row rounded-lg border border-zinc-800/90 bg-[#09090d] p-1">
          {(
            [
              { id: 'refine', label: 'Refino' },
              { id: 'adjust', label: 'Ajustes' },
            ] as const
          ).map((tab) => {
            const selected = activeTab === tab.id;
            return (
              <Pressable
                key={tab.id}
                accessibilityRole="tab"
                accessibilityState={{ selected }}
                onPress={() => selectTab(tab.id)}
                className={cn(
                  'min-h-[32px] flex-1 items-center justify-center rounded-md border active:opacity-80',
                  selected
                    ? 'border-zinc-700/70 bg-[#18181f]'
                    : 'border-transparent bg-transparent'
                )}
              >
                <Text
                  className={cn(
                    'font-sans-semibold text-xs',
                    selected ? 'text-[#faf7f2]' : 'text-zinc-400'
                  )}
                >
                  {tab.label}
                </Text>
              </Pressable>
            );
          })}
        </View>

        {activeTab === 'refine' ? (
          <>
            {/* 2x3 Studio Refinement Selector Grid */}
            <View className="gap-1.5">
              {[0, 3].map((rowStart) => (
                <View key={rowStart} className="flex-row gap-1.5">
                  {STUDIO_STYLES.slice(rowStart, rowStart + 3).map((style) => {
                    const selected = currentMode === style.id;
                    const styleLocked = isDemo && style.id !== 'studio_line';
                    return (
                      <Pressable
                        key={style.id}
                        accessibilityRole="radio"
                        accessibilityLabel={style.a11yLabel}
                        accessibilityState={{ selected }}
                        onPress={() => setMode(style.id)}
                        className={cn(
                          'relative min-h-[54px] flex-1 items-center justify-center rounded-lg border px-1.5 py-1.5 active:opacity-80',
                          selected
                            ? 'border-orange-500/80 bg-orange-600/20'
                            : 'border-zinc-800 bg-zinc-950'
                        )}
                      >
                        {styleLocked ? (
                          <View className="absolute right-1.5 top-1 flex-row items-center gap-0.5">
                            <Lock size={9} color="#fb923c" />
                            <Text className="font-sans-bold text-[7px] uppercase text-orange-400">
                              PLUS
                            </Text>
                          </View>
                        ) : null}
                        <View className="mb-1">
                          {style.renderIcon(selected)}
                        </View>
                        <Text
                          numberOfLines={1}
                          className={cn(
                            'text-center font-sans-semibold text-[11px] leading-tight',
                            selected ? 'text-orange-300' : 'text-zinc-200'
                          )}
                        >
                          {style.label}
                        </Text>
                        <Text
                          numberOfLines={1}
                          className={cn(
                            'text-center font-sans text-[9px] leading-tight',
                            selected ? 'text-orange-200/80' : 'text-zinc-500'
                          )}
                        >
                          {style.subtitle}
                        </Text>
                      </Pressable>
                    );
                  })}
                </View>
              ))}
            </View>

            {/* Context-Aware Studio Refinement Slider */}
            <View className="mt-2.5 flex-row items-center justify-between">
              <Text className="font-sans-semibold text-xs text-white">
                {activeStyle.sliderLabel}
              </Text>
              <Text variant="caption" className="text-zinc-300">
                {params.threshold > 0
                  ? `+${params.threshold}`
                  : params.threshold}
              </Text>
            </View>

            <Slider
              minimumValue={-50}
              maximumValue={50}
              step={1}
              value={params.threshold}
              onValueChange={(val: number) =>
                onChangeParams({ ...params, threshold: Math.round(val) })
              }
              onSlidingComplete={(val: number) =>
                onCommitThreshold(Math.round(val))
              }
              minimumTrackTintColor="#ea580c"
              maximumTrackTintColor="#3f3f46"
              thumbTintColor="#ffffff"
              accessibilityLabel={`Ajustar ${activeStyle.sliderLabel}`}
              style={{ height: 34, marginTop: 2 }}
            />

            {/* Stroke thickness selector for line/stipple/blackwork/dotwork */}
            {activeStyle.supportsStroke ? (
              <View className="mt-1 flex-row items-center justify-between">
                <Text className="font-sans-medium text-xs text-zinc-300">
                  Espessura do traço
                </Text>
                <View className="flex-row items-center rounded-lg border border-zinc-800 bg-zinc-950 p-1">
                  {([0, 1, 2] as const).map((sw) => {
                    const active = currentStroke === sw;
                    return (
                      <Pressable
                        key={sw}
                        accessibilityRole="button"
                        accessibilityLabel={`Espessura ${sw === 0 ? 'normal' : `+${sw}`}`}
                        accessibilityState={{ selected: active }}
                        onPress={() => setStrokeWidth(sw)}
                        className={cn(
                          'min-h-[30px] justify-center rounded-md px-3 active:opacity-80',
                          active ? 'bg-zinc-800' : 'bg-transparent'
                        )}
                      >
                        <Text
                          className={cn(
                            'font-sans-semibold text-xs',
                            active ? 'text-white' : 'text-zinc-400'
                          )}
                        >
                          {sw === 0 ? '1x' : `+${sw}`}
                        </Text>
                      </Pressable>
                    );
                  })}
                </View>
              </View>
            ) : null}
          </>
        ) : eraserActive ? (
          <View>
            {/* Eraser Mode Header */}
            <View className="mb-2 flex-row items-center justify-between">
              <View className="flex-row items-center gap-2">
                <Eraser size={16} color="#fb923c" />
                <Text className="font-sans-semibold text-sm text-white">
                  Borracha
                </Text>
                {eraseCount > 0 ? (
                  <Text className="font-sans-medium text-xs text-zinc-400">
                    · {eraseCount} {eraseCount === 1 ? 'traço' : 'traços'}
                  </Text>
                ) : null}
              </View>
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Concluir edição com borracha"
                onPress={() => {
                  setEraserActive(false);
                  setCalibratingTip(false);
                }}
                className="min-h-[32px] flex-row items-center gap-1 rounded-md border border-orange-600/60 bg-orange-600/20 px-3 active:opacity-80"
              >
                <Check size={14} color="#fb923c" />
                <Text className="font-sans-semibold text-xs text-orange-400">
                  Concluir
                </Text>
              </Pressable>
            </View>

            {/* Tip Size Calibration */}
            <View className="flex-row items-center justify-between">
              <Text className="font-sans-medium text-xs text-zinc-300">
                Ponta da borracha
              </Text>
              <View className="flex-row items-center gap-2">
                <View className="h-7 w-7 items-center justify-center rounded-md border border-zinc-800 bg-zinc-950">
                  <View
                    style={{
                      width: dotPreviewDiameter,
                      height: dotPreviewDiameter,
                      borderRadius: dotPreviewDiameter / 2,
                      backgroundColor: '#ffffff',
                    }}
                  />
                </View>
                <Text className="font-sans-semibold text-xs text-orange-400">
                  {formatCm(eraserTipMm)} mm
                </Text>
              </View>
            </View>

            <Slider
              testID="eraser-tip-slider"
              minimumValue={MIN_ERASER_TIP_MM}
              maximumValue={MAX_ERASER_TIP_MM}
              step={ERASER_TIP_STEP_MM}
              value={eraserTipMm}
              onValueChange={(val: number) => {
                setCalibratingTip(true);
                setEraserTipMm(snapTipMm(val));
              }}
              onSlidingComplete={(val: number) => {
                setEraserTipMm(snapTipMm(val));
                setCalibratingTip(false);
              }}
              minimumTrackTintColor="#ea580c"
              maximumTrackTintColor="#3f3f46"
              thumbTintColor="#ffffff"
              accessibilityLabel="Calibrar tamanho da ponta da borracha"
              style={{ height: 34, marginTop: 2 }}
            />

            {/* Quick Tip Presets */}
            <View className="mt-1 flex-row gap-1.5">
              {ERASER_TIP_PRESETS_MM.map((mm) => {
                const selected = eraserTipMm === mm;
                return (
                  <Pressable
                    key={mm}
                    accessibilityRole="button"
                    accessibilityLabel={`Ponta ${formatCm(mm)} milímetros`}
                    accessibilityState={{ selected }}
                    onPress={() => {
                      setCalibratingTip(false);
                      setEraserTipMm(mm);
                    }}
                    className={cn(
                      'min-h-[30px] flex-1 items-center justify-center rounded-md border px-2 active:opacity-80',
                      selected
                        ? 'border-orange-600/70 bg-orange-600/20'
                        : 'border-zinc-800 bg-zinc-950'
                    )}
                  >
                    <Text
                      className={cn(
                        'font-sans-semibold text-[11px]',
                        selected ? 'text-orange-400' : 'text-zinc-400'
                      )}
                    >
                      {formatCm(mm)} mm
                    </Text>
                  </Pressable>
                );
              })}
            </View>

            {/* Undo & Clear Strokes */}
            <View className="mt-2 flex-row gap-2">
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Desfazer último traço da borracha"
                disabled={eraseCount === 0}
                onPress={handleUndoErase}
                className="min-h-[36px] flex-1 flex-row items-center justify-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-950 px-3 active:opacity-80 disabled:opacity-40"
              >
                <Undo2 size={15} color="#a1a1aa" />
                <Text className="font-sans-medium text-xs text-white">
                  Desfazer
                </Text>
              </Pressable>
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Limpar todos os traços da borracha"
                disabled={eraseCount === 0 && pendingStrokes.length === 0}
                onPress={handleClearErase}
                className="min-h-[36px] flex-1 flex-row items-center justify-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-950 px-3 active:opacity-80 disabled:opacity-40"
              >
                <Trash2 size={15} color="#a1a1aa" />
                <Text className="font-sans-medium text-xs text-white">
                  Limpar
                </Text>
              </Pressable>
            </View>
          </View>
        ) : (
          <>
            {/* Studio Editing Tools: Borracha, Espelhar, Girar, Inverter */}
            <View className="flex-row gap-2">
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Abrir ferramenta borracha"
                disabled={!stencil}
                onPress={() => setEraserActive(true)}
                className={cn(
                  'min-h-[40px] flex-1 flex-row items-center justify-between rounded-lg border px-3 active:opacity-80 disabled:opacity-40',
                  eraseCount > 0
                    ? 'border-orange-600/60 bg-orange-600/15'
                    : 'border-zinc-800 bg-zinc-950'
                )}
              >
                <View className="flex-row items-center gap-2">
                  <Eraser
                    size={16}
                    color={eraseCount > 0 ? '#fb923c' : '#a1a1aa'}
                  />
                  <Text className="font-sans-medium text-xs text-white">
                    Borracha
                  </Text>
                </View>
                <Text
                  className={cn(
                    'font-sans-semibold text-[11px]',
                    eraseCount > 0 ? 'text-orange-400' : 'text-zinc-400'
                  )}
                >
                  {eraseCount > 0 ? `${eraseCount}` : 'Abrir'}
                </Text>
              </Pressable>

              <Pressable
                accessibilityRole="switch"
                accessibilityLabel="Espelhar imagem horizontalmente"
                accessibilityState={{ checked: currentMirror }}
                onPress={toggleMirror}
                className={cn(
                  'min-h-[40px] flex-1 flex-row items-center justify-between rounded-lg border px-3 active:opacity-80',
                  currentMirror
                    ? 'border-orange-600/60 bg-orange-600/15'
                    : 'border-zinc-800 bg-zinc-950'
                )}
              >
                <View className="flex-row items-center gap-2">
                  <FlipHorizontal2
                    size={16}
                    color={currentMirror ? '#fb923c' : '#a1a1aa'}
                  />
                  <Text className="font-sans-medium text-xs text-white">
                    Espelhar
                  </Text>
                </View>
                <Text
                  className={cn(
                    'font-sans-semibold text-[11px] uppercase',
                    currentMirror ? 'text-orange-400' : 'text-zinc-400'
                  )}
                >
                  {currentMirror ? 'On' : 'Off'}
                </Text>
              </Pressable>
            </View>

            <View className="mt-2 flex-row gap-2">
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Girar imagem 90 graus"
                onPress={rotateClockwise}
                className="min-h-[40px] flex-1 flex-row items-center justify-center gap-2 rounded-lg border border-zinc-800 bg-zinc-950 px-3 active:opacity-80"
              >
                <RotateCw size={16} color="#a1a1aa" />
                <Text className="font-sans-medium text-xs text-white">
                  Girar ({currentRotate}°)
                </Text>
              </Pressable>

              <Pressable
                accessibilityRole="switch"
                accessibilityLabel="Inverter preto e branco"
                accessibilityState={{ checked: params.invert }}
                onPress={toggleInvert}
                className={cn(
                  'min-h-[40px] flex-1 flex-row items-center justify-between rounded-lg border px-3 active:opacity-80',
                  params.invert
                    ? 'border-orange-600/60 bg-orange-600/15'
                    : 'border-zinc-800 bg-zinc-950'
                )}
              >
                <View className="flex-row items-center gap-2">
                  <Contrast
                    size={16}
                    color={params.invert ? '#fb923c' : '#a1a1aa'}
                  />
                  <Text className="font-sans-medium text-xs text-white">
                    Inverter cores
                  </Text>
                </View>
                <Text
                  className={cn(
                    'font-sans-semibold text-[11px] uppercase',
                    params.invert ? 'text-orange-400' : 'text-zinc-400'
                  )}
                >
                  {params.invert ? 'On' : 'Off'}
                </Text>
              </Pressable>
            </View>

            {/* Crop Presets */}
            <View className="mt-2 flex-row items-center justify-between">
              <View className="flex-row items-center gap-1.5">
                <Crop size={14} color="#a1a1aa" />
                <Text className="font-sans-medium text-xs text-zinc-300">
                  Recortar
                </Text>
              </View>
              <View className="flex-row gap-1.5">
                {CROP_PRESETS.map((preset) => {
                  const selected = cropsMatch(params.crop, preset.value);
                  return (
                    <Pressable
                      key={preset.label}
                      accessibilityRole="button"
                      accessibilityLabel={`Recorte ${preset.label}`}
                      accessibilityState={{ selected }}
                      onPress={() => setCrop(preset.value)}
                      className={cn(
                        'min-h-[30px] justify-center rounded-md border px-2 active:opacity-80',
                        selected
                          ? 'border-orange-600/70 bg-orange-600/20'
                          : 'border-zinc-800 bg-zinc-950'
                      )}
                    >
                      <Text
                        className={cn(
                          'font-sans-semibold text-[11px]',
                          selected ? 'text-orange-400' : 'text-zinc-400'
                        )}
                      >
                        {preset.label}
                      </Text>
                    </Pressable>
                  );
                })}
              </View>
            </View>

            {/* Physical Width Resize in cm */}
            <View className="mt-2 gap-1.5">
              <View className="flex-row items-center justify-between">
                <Text className="font-sans-medium text-xs text-zinc-300">
                  Largura ({formatCm(currentWidthCm)} cm)
                </Text>
                <View className="flex-row items-center gap-1.5">
                  <Pressable
                    accessibilityRole="button"
                    accessibilityLabel="Diminuir largura em 0,5 cm"
                    disabled={currentScale <= 25}
                    onPress={() => stepWidthCm(-0.5)}
                    className="min-h-[28px] min-w-[32px] items-center justify-center rounded-md border border-zinc-800 bg-zinc-950 px-2 active:opacity-80 disabled:opacity-40"
                  >
                    <Text className="font-sans-semibold text-xs text-white">
                      −
                    </Text>
                  </Pressable>
                  <Pressable
                    accessibilityRole="button"
                    accessibilityLabel="Aumentar largura em 0,5 cm"
                    disabled={currentScale >= 100}
                    onPress={() => stepWidthCm(0.5)}
                    className="min-h-[28px] min-w-[32px] items-center justify-center rounded-md border border-zinc-800 bg-zinc-950 px-2 active:opacity-80 disabled:opacity-40"
                  >
                    <Text className="font-sans-semibold text-xs text-white">
                      +
                    </Text>
                  </Pressable>
                </View>
              </View>

              <View className="flex-row gap-1.5">
                {widthPresetsCm.map((preset) => {
                  const selected = currentScale === preset.scalePct;
                  return (
                    <Pressable
                      key={preset.scalePct}
                      accessibilityRole="button"
                      accessibilityLabel={`Largura ${preset.label}`}
                      accessibilityState={{ selected }}
                      onPress={() => setScalePct(preset.scalePct)}
                      className={cn(
                        'min-h-[30px] flex-1 items-center justify-center rounded-md border px-2 active:opacity-80',
                        selected
                          ? 'border-orange-600/70 bg-orange-600/20'
                          : 'border-zinc-800 bg-zinc-950'
                      )}
                    >
                      <Text
                        className={cn(
                          'font-sans-semibold text-[11px]',
                          selected ? 'text-orange-400' : 'text-zinc-400'
                        )}
                      >
                        {preset.label}
                      </Text>
                    </Pressable>
                  );
                })}
              </View>
            </View>
          </>
        )}
      </View>

      {/* Secondary Export Actions: Compartilhar & Baixar */}
      <View className="mt-2.5 flex-row gap-3">
        <View className="flex-1">
          <Button
            label="Compartilhar"
            variant="secondary"
            loading={exporting === 'share'}
            disabled={loading || !stencil || exporting !== null}
            onPress={handleShare}
            icon={<Share2 size={18} color="#ffffff" />}
            accessibilityLabel="Compartilhar imagem refinada"
          />
        </View>
        <View className="flex-1">
          <Button
            label="Baixar"
            variant="secondary"
            loading={exporting === 'download'}
            disabled={loading || !stencil || exporting !== null}
            onPress={handleDownload}
            icon={<Download size={18} color="#ffffff" />}
            accessibilityLabel="Baixar imagem na galeria"
          />
        </View>
      </View>

      {/* Primary Bottom Actions: Refazer (outline) & Imprimir (primary orange) */}
      <View className="mt-2.5 flex-row gap-3">
        <View className="flex-1">
          <Button
            label="Refazer"
            variant="outline"
            onPress={onRetake}
            icon={<RotateCcw size={18} color="#ffffff" />}
            accessibilityLabel="Refazer foto da arte"
          />
        </View>
        <View className="flex-[1.4]">
          <Button
            label="Imprimir"
            variant="primary"
            disabled={loading || !stencil}
            onPress={handlePrint}
            icon={<Printer size={18} color="#ffffff" />}
            accessibilityLabel="Imprimir decalque na impressora térmica"
          />
        </View>
      </View>
    </SafeAreaView>
  );
}
