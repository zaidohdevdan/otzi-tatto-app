import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { Lock, Sparkles } from 'lucide-react';
import clsx from 'clsx';
import {
  buildAdaptiveCursorCss,
  createImageLumaGrid,
  CursorTone,
  ImageLumaGrid,
  resolveCursorToneFromLuma,
  sampleLumaAtNormalizedPoint,
} from '@/lib/adaptiveCursor';
import {
  computeContainedImageRect,
  MAX_STROKE_POINTS,
  normalizedRadiusToScreenPx,
  pointerToNormalizedPoint,
  shouldAppendErasePoint,
  strokeToSvgPath,
  tipMmToNormalizedRadius,
} from '@/lib/eraserGeometry';
import { CanvasSurface, EraseStroke, StencilResult } from '@/lib/types';
import { BeforeAfterCompare } from './BeforeAfterCompare';

export interface StencilCanvasProps {
  originalUrl: string;
  stencil: StencilResult | null;
  loading: boolean;
  aiExtracting: boolean;
  aiTask?: 'extract' | 'remove_bg' | null;
  isDemo: boolean;
  surface: CanvasSurface;
  zoomed: boolean;
  compareMode: boolean;
  eraserActive: boolean;
  eraserTipMm: number;
  committedStrokes: EraseStroke[];
  onCommitStroke: (stroke: EraseStroke) => void;
  onOpenPaywall: (reason?: string) => void;
}

export function StencilCanvas({
  originalUrl,
  stencil,
  loading,
  aiExtracting,
  aiTask = null,
  isDemo,
  surface,
  zoomed,
  compareMode,
  eraserActive,
  eraserTipMm,
  committedStrokes,
  onCommitStroke,
  onOpenPaywall,
}: StencilCanvasProps) {
  const boxRef = useRef<HTMLDivElement | null>(null);
  const [boxSize, setBoxSize] = useState({ width: 0, height: 0 });
  const [activeStroke, setActiveStroke] = useState<EraseStroke | null>(null);
  const activeStrokeRef = useRef<EraseStroke | null>(null);
  const [cursorPos, setCursorPos] = useState<{ x: number; y: number } | null>(
    null
  );
  const [pendingStrokes, setPendingStrokes] = useState<EraseStroke[]>([]);
  const lumaGridRef = useRef<ImageLumaGrid | null>(null);
  const defaultCursorTone: CursorTone =
    surface === 'darkroom' ? 'light' : 'dark';
  const [eraserCursorTone, setEraserCursorTone] =
    useState<CursorTone>(defaultCursorTone);
  const eraserCursorToneRef = useRef<CursorTone>(defaultCursorTone);

  const setAdaptiveEraserTone = useCallback((next: CursorTone) => {
    if (next !== eraserCursorToneRef.current) {
      eraserCursorToneRef.current = next;
      setEraserCursorTone(next);
    }
  }, []);

  useEffect(() => {
    setAdaptiveEraserTone(defaultCursorTone);
  }, [defaultCursorTone, setAdaptiveEraserTone]);

  useEffect(() => {
    lumaGridRef.current = null;
  }, [stencil?.previewUrl]);

  useEffect(() => {
    if (!loading) {
      setPendingStrokes([]);
    }
  }, [loading, stencil?.previewUrl]);

  useEffect(() => {
    const el = boxRef.current;
    if (!el) return;
    const update = () => {
      setBoxSize({ width: el.clientWidth, height: el.clientHeight });
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const imageRect = useMemo(
    () =>
      stencil
        ? computeContainedImageRect(
            boxSize.width,
            boxSize.height,
            stencil.widthPx,
            stencil.heightPx
          )
        : { x: 0, y: 0, width: 0, height: 0 },
    [boxSize.width, boxSize.height, stencil]
  );

  const normalizedTipRadius = tipMmToNormalizedRadius(eraserTipMm);
  const tipScreenRadiusPx = normalizedRadiusToScreenPx(
    normalizedTipRadius,
    imageRect
  );

  const overlayStrokes = useMemo(
    () =>
      activeStroke ? [...pendingStrokes, activeStroke] : [...pendingStrokes],
    [activeStroke, pendingStrokes]
  );

  const toLocalCoords = (e: React.PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    return {
      x: e.clientX - rect.left,
      y: e.clientY - rect.top,
    };
  };

  const updateEraserCursorTone = useCallback(
    (x: number, y: number) => {
      const grid = lumaGridRef.current;
      if (
        !grid ||
        imageRect.width <= 0 ||
        imageRect.height <= 0 ||
        x < imageRect.x ||
        x > imageRect.x + imageRect.width ||
        y < imageRect.y ||
        y > imageRect.y + imageRect.height
      ) {
        setAdaptiveEraserTone(defaultCursorTone);
        return;
      }
      const nx = (x - imageRect.x) / imageRect.width;
      const ny = (y - imageRect.y) / imageRect.height;
      const luma = sampleLumaAtNormalizedPoint(
        grid,
        nx,
        ny,
        surface === 'darkroom'
      );
      setAdaptiveEraserTone(
        resolveCursorToneFromLuma(luma, eraserCursorToneRef.current)
      );
    },
    [imageRect, surface, defaultCursorTone, setAdaptiveEraserTone]
  );

  const handlePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!eraserActive || !stencil) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    const { x, y } = toLocalCoords(e);
    setCursorPos({ x, y });
    updateEraserCursorTone(x, y);
    const pt = pointerToNormalizedPoint(x, y, imageRect, tipScreenRadiusPx);
    if (!pt) {
      activeStrokeRef.current = null;
      setActiveStroke(null);
      return;
    }
    const stroke: EraseStroke = {
      radius: normalizedTipRadius,
      points: [pt],
    };
    activeStrokeRef.current = stroke;
    setActiveStroke(stroke);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!eraserActive || !stencil) return;
    const { x, y } = toLocalCoords(e);
    setCursorPos({ x, y });
    updateEraserCursorTone(x, y);
    const cur = activeStrokeRef.current;
    if (!cur) return;
    const pt = pointerToNormalizedPoint(x, y, imageRect, tipScreenRadiusPx);
    if (!pt || cur.points.length >= MAX_STROKE_POINTS) return;
    const last = cur.points[cur.points.length - 1];
    if (!shouldAppendErasePoint(last, pt)) return;
    const updated: EraseStroke = {
      ...cur,
      points: [...cur.points, pt],
    };
    activeStrokeRef.current = updated;
    setActiveStroke(updated);
  };

  const finishStroke = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
    const finished = activeStrokeRef.current;
    activeStrokeRef.current = null;
    setActiveStroke(null);
    if (finished && finished.points.length > 0) {
      setPendingStrokes((prev) => [...prev, finished]);
      onCommitStroke(finished);
    }
  };

  return (
    <div
      data-testid="stencil-canvas"
      className={clsx(
        'relative flex flex-1 flex-col overflow-hidden rounded-2xl border transition-colors duration-150',
        eraserActive
          ? 'border-orange-500/80'
          : 'border-white/[0.12] shadow-[0_24px_60px_-20px_rgba(0,0,0,0.85)]',
        surface === 'carbon'
          ? 'bg-[#f4f0fb]'
          : surface === 'darkroom'
            ? 'bg-[#121318]'
            : 'bg-white'
      )}
    >
      <div ref={boxRef} className="relative min-h-0 flex-1 overflow-hidden">
        {compareMode && stencil ? (
          <BeforeAfterCompare
            originalUrl={originalUrl}
            stencilUrl={stencil.previewUrl}
            surface={surface}
          />
        ) : (
          <div
            className="relative flex h-full w-full items-center justify-center overflow-auto transition-transform duration-200 ease-[cubic-bezier(0.23,1,0.32,1)]"
            style={{
              transform: zoomed ? 'scale(1.65)' : 'scale(1)',
              transformOrigin: 'center center',
            }}
          >
            {stencil ? (
              <img
                src={stencil.previewUrl}
                alt="Decalque preparado em estúdio"
                draggable={false}
                onLoad={(e) => {
                  lumaGridRef.current = createImageLumaGrid(
                    e.currentTarget,
                    '#ffffff'
                  );
                }}
                data-transitioning={loading ? 'true' : 'false'}
                className={clsx(
                  'otzi-state-blur h-full w-full object-contain',
                  surface === 'darkroom' && 'invert'
                )}
              />
            ) : (
              <img
                src={originalUrl}
                alt="Referência enviada"
                draggable={false}
                className="h-full w-full object-contain opacity-35 blur-[2px]"
              />
            )}

            {stencil && surface === 'carbon' ? (
              <div
                aria-hidden="true"
                className="pointer-events-none absolute inset-0 bg-[#4c1d95] mix-blend-screen"
              />
            ) : null}
          </div>
        )}

        {/* Precision SVG Eraser Overlay + Pointer Layer */}
        {stencil &&
        !compareMode &&
        (eraserActive || overlayStrokes.length > 0) ? (
          <svg
            aria-hidden="true"
            width={boxSize.width}
            height={boxSize.height}
            className="pointer-events-none absolute inset-0"
          >
            {overlayStrokes.map((stroke, idx) => {
              const rPx = normalizedRadiusToScreenPx(stroke.radius, imageRect);
              if (stroke.points.length === 1) {
                const pt = stroke.points[0];
                return (
                  <circle
                    key={`dot-${idx}`}
                    cx={imageRect.x + pt.x * imageRect.width}
                    cy={imageRect.y + pt.y * imageRect.height}
                    r={rPx}
                    fill="#ffffff"
                  />
                );
              }
              const d = strokeToSvgPath(stroke, imageRect);
              return d ? (
                <path
                  key={`path-${idx}`}
                  d={d}
                  stroke="#ffffff"
                  strokeWidth={rPx * 2}
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  fill="none"
                />
              ) : null;
            })}
            {eraserActive && cursorPos ? (
              <g>
                <circle
                  cx={cursorPos.x}
                  cy={cursorPos.y}
                  r={tipScreenRadiusPx}
                  stroke={eraserCursorTone === 'dark' ? '#000000' : '#ffffff'}
                  strokeOpacity={0.65}
                  strokeWidth={3.2}
                  fill="none"
                />
                <circle
                  cx={cursorPos.x}
                  cy={cursorPos.y}
                  r={tipScreenRadiusPx}
                  stroke="#ea580c"
                  strokeWidth={1.75}
                  fill="rgba(234,88,12,0.14)"
                />
              </g>
            ) : null}
          </svg>
        ) : null}

        {eraserActive && stencil && !compareMode ? (
          <div
            data-testid="eraser-pointer-layer"
            data-cursor-tone={eraserCursorTone}
            onPointerDown={handlePointerDown}
            onPointerMove={handlePointerMove}
            onPointerUp={finishStroke}
            onPointerCancel={() => {
              activeStrokeRef.current = null;
              setActiveStroke(null);
              setCursorPos(null);
              setAdaptiveEraserTone(defaultCursorTone);
            }}
            onPointerLeave={() => {
              if (!activeStrokeRef.current) {
                setCursorPos(null);
                setAdaptiveEraserTone(defaultCursorTone);
              }
            }}
            style={{
              touchAction: 'none',
              cursor: buildAdaptiveCursorCss('crosshair', eraserCursorTone),
            }}
            className="absolute inset-0 z-10"
          />
        ) : null}

        {/* Top status floating badges */}
        {eraserActive && !compareMode ? (
          <div className="pointer-events-none absolute left-3 top-3 z-20 inline-flex items-center gap-1.5 rounded-full bg-orange-600/95 px-3 py-1 text-[11px] font-semibold text-white shadow-md">
            <span>Arraste para apagar</span>
            {committedStrokes.length > 0 ? (
              <span className="tabular-nums opacity-90">
                · {committedStrokes.length}{' '}
                {committedStrokes.length === 1 ? 'traço' : 'traços'}
              </span>
            ) : null}
          </div>
        ) : null}

        {/* Loading / AI Extraction Overlay */}
        {loading ? (
          <div className="pointer-events-none absolute inset-0 z-20 flex items-center justify-center bg-black/25 backdrop-blur-[1px]">
            <div className="inline-flex items-center gap-2.5 rounded-full border border-white/15 bg-[#0e0c10]/95 px-4 py-2 text-xs font-semibold text-[#faf7f2] shadow-xl">
              <span className="h-3.5 w-3.5 animate-spin rounded-full border-2 border-orange-500 border-t-transparent" />
              {aiExtracting ? (
                <span className="inline-flex items-center gap-1.5">
                  <Sparkles className="h-3.5 w-3.5 text-orange-400" />
                  {aiTask === 'remove_bg'
                    ? 'Removendo fundo com IA…'
                    : 'Isolando tatuagem da pele (IA)…'}
                </span>
              ) : (
                <span>Preparando refino…</span>
              )}
            </div>
          </div>
        ) : null}
      </div>

      {/* Demo Protection Lock Strip - docked cleanly below stage so it never overlaps artwork, eraser, or compare labels */}
      {isDemo && stencil ? (
        <button
          type="button"
          data-testid="demo-lock-strip"
          onClick={() =>
            onOpenPaywall(
              "Você está vendo a prévia com marca d'água. Assine o plano Plus ou Pro para baixar e compartilhar o PNG limpo."
            )
          }
          className="otzi-pressable z-20 flex w-full shrink-0 items-center justify-center gap-1.5 border-t border-orange-500/25 bg-[#110c0a] px-3 py-1.5 text-[10px] font-bold uppercase tracking-wider text-orange-300 transition-colors hover:bg-[#1a120d]"
        >
          <Lock className="h-3 w-3 shrink-0 text-orange-400" />
          <span className="truncate">Prévia Demo · Destravar PNG</span>
        </button>
      ) : null}
    </div>
  );
}
