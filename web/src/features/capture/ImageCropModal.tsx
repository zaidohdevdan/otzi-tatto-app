import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import * as Dialog from '@radix-ui/react-dialog';
import { Check, Crop, Maximize2, RotateCw, X } from 'lucide-react';
import clsx from 'clsx';
import {
  AdaptiveCursorShape,
  buildAdaptiveCursorCss,
  createImageLumaGrid,
  CursorTone,
  ImageLumaGrid,
  resolveCursorToneFromLuma,
  sampleLumaAtNormalizedPoint,
} from '@/lib/adaptiveCursor';
import { computeContainedImageRect } from '@/lib/eraserGeometry';
import { CropRect, RotateDeg } from '@/lib/types';

export interface ImageCropModalProps {
  open: boolean;
  imageUrl: string;
  imageWidth: number;
  imageHeight: number;
  submitting?: boolean;
  onCancel: () => void;
  onUseFull: () => void;
  onConfirmCrop: (crop: CropRect, rotateDeg: RotateDeg) => void;
}

const MIN_CROP_FRAC = 0.08;
const FULL_CROP: CropRect = { x: 0, y: 0, width: 1, height: 1 };

type DragKind =
  'move' | 'draw' | 'nw' | 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w';

interface DragSession {
  kind: DragKind;
  startX: number;
  startY: number;
  initialCrop: CropRect;
}

function clampCrop(c: CropRect): CropRect {
  const w = Math.max(MIN_CROP_FRAC, Math.min(1, c.width));
  const h = Math.max(MIN_CROP_FRAC, Math.min(1, c.height));
  const x = Math.max(0, Math.min(1 - w, c.x));
  const y = Math.max(0, Math.min(1 - h, c.y));
  return { x, y, width: w, height: h };
}

function aspectCrop(
  targetRatio: number,
  stageW: number,
  stageH: number
): CropRect {
  const imgRatio = stageW / Math.max(1, stageH);
  let width = 0.78;
  let height = (width * imgRatio) / targetRatio;
  if (height > 0.84) {
    height = 0.84;
    width = (height * targetRatio) / Math.max(0.01, imgRatio);
  }
  width = Math.max(MIN_CROP_FRAC, Math.min(0.96, width));
  height = Math.max(MIN_CROP_FRAC, Math.min(0.96, height));
  return {
    x: (1 - width) / 2,
    y: (1 - height) / 2,
    width,
    height,
  };
}

export function ImageCropModal({
  open,
  imageUrl,
  imageWidth,
  imageHeight,
  submitting = false,
  onCancel,
  onUseFull,
  onConfirmCrop,
}: ImageCropModalProps) {
  const stageElRef = useRef<HTMLDivElement | null>(null);
  const [stageEl, setStageEl] = useState<HTMLDivElement | null>(null);
  const handleStageRef = useCallback((node: HTMLDivElement | null) => {
    stageElRef.current = node;
    setStageEl(node);
  }, []);

  const [boxSize, setBoxSize] = useState({ width: 0, height: 0 });
  const [naturalSize, setNaturalSize] = useState({
    width: imageWidth,
    height: imageHeight,
  });
  const [rotateDeg, setRotateDeg] = useState<RotateDeg>(0);
  const [crop, setCrop] = useState<CropRect>({
    x: 0.08,
    y: 0.08,
    width: 0.84,
    height: 0.84,
  });
  const [rotatedUrl, setRotatedUrl] = useState<string | null>(null);
  const dragRef = useRef<DragSession | null>(null);

  const lumaGridRef = useRef<ImageLumaGrid | null>(null);
  const [cursorTone, setCursorTone] = useState<CursorTone>('light');
  const cursorToneRef = useRef<CursorTone>('light');

  const setAdaptiveTone = useCallback((next: CursorTone) => {
    if (next !== cursorToneRef.current) {
      cursorToneRef.current = next;
      setCursorTone(next);
    }
  }, []);

  useEffect(() => {
    if (open) {
      setRotateDeg(0);
      setCrop({ x: 0.08, y: 0.08, width: 0.84, height: 0.84 });
      setNaturalSize({ width: imageWidth, height: imageHeight });
      lumaGridRef.current = null;
      setAdaptiveTone('light');
    }
  }, [open, imageUrl, imageWidth, imageHeight, setAdaptiveTone]);

  // Render rotated offscreen preview whenever rotateDeg != 0 so object-contain bounds always stay accurate.
  useEffect(() => {
    lumaGridRef.current = null;
    if (!open || rotateDeg === 0 || !imageUrl) {
      setRotatedUrl(null);
      return;
    }
    let cancelled = false;
    let objectUrl: string | null = null;
    const img = new Image();
    img.onload = () => {
      if (cancelled) return;
      const w = Math.max(1, img.naturalWidth || imageWidth);
      const h = Math.max(1, img.naturalHeight || imageHeight);
      const swapped = rotateDeg === 90 || rotateDeg === 270;
      const outW = swapped ? h : w;
      const outH = swapped ? w : h;
      const scale = Math.min(1, 1400 / Math.max(outW, outH));
      const cw = Math.max(1, Math.round(outW * scale));
      const ch = Math.max(1, Math.round(outH * scale));
      const canvas = document.createElement('canvas');
      canvas.width = cw;
      canvas.height = ch;
      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      ctx.translate(cw / 2, ch / 2);
      ctx.rotate((rotateDeg * Math.PI) / 180);
      ctx.drawImage(
        img,
        -(w * scale) / 2,
        -(h * scale) / 2,
        w * scale,
        h * scale
      );
      canvas.toBlob(
        (blob) => {
          if (!blob || cancelled) return;
          objectUrl = URL.createObjectURL(blob);
          setRotatedUrl(objectUrl);
        },
        'image/jpeg',
        0.92
      );
    };
    img.src = imageUrl;
    return () => {
      cancelled = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [open, rotateDeg, imageUrl, imageWidth, imageHeight]);

  const measureStage = useCallback(() => {
    const el = stageElRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const width = el.clientWidth || Math.round(rect.width);
    const height = el.clientHeight || Math.round(rect.height);
    if (width > 0 && height > 0) {
      setBoxSize((prev) =>
        prev.width === width && prev.height === height
          ? prev
          : { width, height }
      );
    }
  }, []);

  useEffect(() => {
    if (!open || !stageEl) return;
    measureStage();
    const rafId =
      typeof requestAnimationFrame !== 'undefined'
        ? requestAnimationFrame(measureStage)
        : 0;
    const observer =
      typeof ResizeObserver !== 'undefined'
        ? new ResizeObserver(measureStage)
        : null;
    observer?.observe(stageEl);
    return () => {
      if (rafId && typeof cancelAnimationFrame !== 'undefined') {
        cancelAnimationFrame(rafId);
      }
      observer?.disconnect();
    };
  }, [open, stageEl, measureStage]);

  const baseW = naturalSize.width || imageWidth;
  const baseH = naturalSize.height || imageHeight;
  const effectiveW = rotateDeg === 90 || rotateDeg === 270 ? baseH : baseW;
  const effectiveH = rotateDeg === 90 || rotateDeg === 270 ? baseW : baseH;

  const imageRect = useMemo(
    () =>
      computeContainedImageRect(
        boxSize.width,
        boxSize.height,
        Math.max(1, effectiveW),
        Math.max(1, effectiveH)
      ),
    [boxSize.width, boxSize.height, effectiveW, effectiveH]
  );

  const getActiveImageRect = useCallback(() => {
    if (imageRect.width > 0 && imageRect.height > 0) {
      return imageRect;
    }
    const el = stageElRef.current;
    if (!el) return imageRect;
    const r = el.getBoundingClientRect();
    const w = el.clientWidth || Math.round(r.width);
    const h = el.clientHeight || Math.round(r.height);
    if (w <= 0 || h <= 0) return imageRect;
    return computeContainedImageRect(
      w,
      h,
      Math.max(1, effectiveW),
      Math.max(1, effectiveH)
    );
  }, [imageRect, effectiveW, effectiveH]);

  const clientToNorm = useCallback(
    (
      clientX: number,
      clientY: number
    ): { x: number; y: number; insideImage: boolean } | null => {
      const el = stageElRef.current;
      const activeRect = getActiveImageRect();
      if (!el || activeRect.width <= 0 || activeRect.height <= 0) {
        return null;
      }
      const r = el.getBoundingClientRect();
      const lx = clientX - r.left - activeRect.x;
      const ly = clientY - r.top - activeRect.y;
      const rawX = lx / activeRect.width;
      const rawY = ly / activeRect.height;
      return {
        x: Math.max(0, Math.min(1, rawX)),
        y: Math.max(0, Math.min(1, rawY)),
        insideImage: rawX >= 0 && rawX <= 1 && rawY >= 0 && rawY <= 1,
      };
    },
    [getActiveImageRect]
  );

  const updateCursorToneAt = useCallback(
    (clientX: number, clientY: number) => {
      const pt = clientToNorm(clientX, clientY);
      const grid = lumaGridRef.current;
      if (!pt || !pt.insideImage || !grid) {
        setAdaptiveTone('light');
        return;
      }
      const luma = sampleLumaAtNormalizedPoint(grid, pt.x, pt.y);
      setAdaptiveTone(resolveCursorToneFromLuma(luma, cursorToneRef.current));
    },
    [clientToNorm, setAdaptiveTone]
  );

  const beginDrag = (e: React.PointerEvent<HTMLElement>, kind: DragKind) => {
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    const pt = clientToNorm(e.clientX, e.clientY);
    if (!pt) return;
    e.stopPropagation();
    e.preventDefault();
    const stageNode = stageElRef.current;
    if (stageNode) {
      try {
        if (!stageNode.hasPointerCapture(e.pointerId)) {
          stageNode.setPointerCapture(e.pointerId);
        }
      } catch {
        // Ignore in environments where pointer capture is unavailable (e.g. synthetic events).
      }
    }
    updateCursorToneAt(e.clientX, e.clientY);
    dragRef.current = {
      kind,
      startX: pt.x,
      startY: pt.y,
      initialCrop: crop,
    };
    if (kind === 'draw') {
      setCrop({
        x: Math.min(1 - MIN_CROP_FRAC, pt.x),
        y: Math.min(1 - MIN_CROP_FRAC, pt.y),
        width: MIN_CROP_FRAC,
        height: MIN_CROP_FRAC,
      });
    }
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    updateCursorToneAt(e.clientX, e.clientY);
    const drag = dragRef.current;
    if (!drag) return;
    const pt = clientToNorm(e.clientX, e.clientY);
    if (!pt) return;
    const dx = pt.x - drag.startX;
    const dy = pt.y - drag.startY;
    const init = drag.initialCrop;

    if (drag.kind === 'draw') {
      const left = Math.min(drag.startX, pt.x);
      const top = Math.min(drag.startY, pt.y);
      const width = Math.max(MIN_CROP_FRAC, Math.abs(pt.x - drag.startX));
      const height = Math.max(MIN_CROP_FRAC, Math.abs(pt.y - drag.startY));
      setCrop(clampCrop({ x: left, y: top, width, height }));
      return;
    }

    if (drag.kind === 'move') {
      setCrop(
        clampCrop({
          x: init.x + dx,
          y: init.y + dy,
          width: init.width,
          height: init.height,
        })
      );
      return;
    }

    let left = init.x;
    let right = init.x + init.width;
    let top = init.y;
    let bottom = init.y + init.height;

    if (drag.kind.includes('w')) {
      left = Math.max(0, Math.min(right - MIN_CROP_FRAC, init.x + dx));
    }
    if (drag.kind.includes('e')) {
      right = Math.min(1, Math.max(left + MIN_CROP_FRAC, right + dx));
    }
    if (drag.kind.includes('n')) {
      top = Math.max(0, Math.min(bottom - MIN_CROP_FRAC, init.y + dy));
    }
    if (drag.kind.includes('s')) {
      bottom = Math.min(1, Math.max(top + MIN_CROP_FRAC, bottom + dy));
    }
    setCrop({
      x: left,
      y: top,
      width: right - left,
      height: bottom - top,
    });
  };

  const endDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    try {
      if (e.currentTarget.hasPointerCapture(e.pointerId)) {
        e.currentTarget.releasePointerCapture(e.pointerId);
      }
    } catch {
      // Ignore synthetic pointer errors.
    }
    dragRef.current = null;
  };

  const cropBoxPx = {
    left: imageRect.x + crop.x * imageRect.width,
    top: imageRect.y + crop.y * imageRect.height,
    width: crop.width * imageRect.width,
    height: crop.height * imageRect.height,
  };

  const handles: {
    kind: DragKind;
    posClass: string;
    cursorShape: AdaptiveCursorShape;
  }[] = [
    { kind: 'nw', posClass: '-left-2 -top-2', cursorShape: 'nwse' },
    {
      kind: 'n',
      posClass: 'left-1/2 -top-2 -translate-x-1/2',
      cursorShape: 'ns',
    },
    { kind: 'ne', posClass: '-right-2 -top-2', cursorShape: 'nesw' },
    {
      kind: 'e',
      posClass: '-right-2 top-1/2 -translate-y-1/2',
      cursorShape: 'ew',
    },
    { kind: 'se', posClass: '-bottom-2 -right-2', cursorShape: 'nwse' },
    {
      kind: 's',
      posClass: '-bottom-2 left-1/2 -translate-x-1/2',
      cursorShape: 'ns',
    },
    { kind: 'sw', posClass: '-bottom-2 -left-2', cursorShape: 'nesw' },
    {
      kind: 'w',
      posClass: '-left-2 top-1/2 -translate-y-1/2',
      cursorShape: 'ew',
    },
  ];

  const handleImageLoad = (e: React.SyntheticEvent<HTMLImageElement>) => {
    const img = e.currentTarget;
    measureStage();
    if (rotateDeg === 0 && img.naturalWidth > 0 && img.naturalHeight > 0) {
      setNaturalSize((prev) =>
        prev.width === img.naturalWidth && prev.height === img.naturalHeight
          ? prev
          : { width: img.naturalWidth, height: img.naturalHeight }
      );
    }
    lumaGridRef.current = createImageLumaGrid(img, '#0b0a0d');
  };

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        if (!next && !submitting) onCancel();
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-50 bg-black/85 backdrop-blur-sm" />
        <Dialog.Content
          aria-describedby="crop-modal-desc"
          className="fixed inset-0 z-50 flex h-[100dvh] flex-col bg-[#080709] text-[#faf7f2] outline-none sm:inset-auto sm:left-1/2 sm:top-1/2 sm:h-[min(92dvh,840px)] sm:w-[min(94vw,56rem)] sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-3xl sm:border sm:border-white/[0.12] sm:shadow-[0_32px_80px_-20px_rgba(0,0,0,0.95)]"
        >
          {/* Header */}
          <div className="safe-top flex shrink-0 items-center justify-between gap-3 border-b border-white/[0.08] px-4 py-3 sm:px-6">
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <Crop className="h-4 w-4 text-orange-400" />
                <Dialog.Title className="font-display text-lg tracking-wider text-[#faf7f2] sm:text-xl">
                  RECORTAR TATUAGEM
                </Dialog.Title>
              </div>
              <Dialog.Description
                id="crop-modal-desc"
                className="mt-0.5 truncate text-[11px] text-stone-400 sm:text-xs"
              >
                Arraste as bordas para isolar só a tatuagem antes de gerar o
                decalque.
              </Dialog.Description>
            </div>

            <button
              type="button"
              disabled={submitting}
              onClick={onCancel}
              aria-label="Cancelar recorte"
              className="otzi-pressable inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-white/[0.1] bg-white/[0.04] text-stone-300 hover:text-white"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          {/* Interactive Stage */}
          <div className="relative flex min-h-0 flex-1 flex-col bg-[#050406] p-3 sm:p-5">
            <div
              ref={handleStageRef}
              data-testid="crop-stage"
              data-cursor-tone={cursorTone}
              onPointerDown={(e) => beginDrag(e, 'draw')}
              onPointerMove={handlePointerMove}
              onPointerUp={endDrag}
              onPointerCancel={endDrag}
              onPointerLeave={() => {
                if (!dragRef.current) setAdaptiveTone('light');
              }}
              style={{
                touchAction: 'none',
                cursor: buildAdaptiveCursorCss('crosshair', cursorTone),
              }}
              className="relative min-h-0 flex-1 select-none overflow-hidden rounded-2xl border border-white/[0.08] bg-[#0b0a0d]"
            >
              <img
                src={rotatedUrl ?? imageUrl}
                alt="Recortar área da tatuagem"
                draggable={false}
                onLoad={handleImageLoad}
                className="pointer-events-none absolute inset-0 h-full w-full object-contain"
              />

              {imageRect.width > 0 && imageRect.height > 0 ? (
                <>
                  {/* Dimmed exterior masks */}
                  <div
                    aria-hidden="true"
                    className="pointer-events-none absolute bg-black/65"
                    style={{
                      left: imageRect.x,
                      top: imageRect.y,
                      width: imageRect.width,
                      height: Math.max(0, cropBoxPx.top - imageRect.y),
                    }}
                  />
                  <div
                    aria-hidden="true"
                    className="pointer-events-none absolute bg-black/65"
                    style={{
                      left: imageRect.x,
                      top: cropBoxPx.top + cropBoxPx.height,
                      width: imageRect.width,
                      height: Math.max(
                        0,
                        imageRect.y +
                          imageRect.height -
                          (cropBoxPx.top + cropBoxPx.height)
                      ),
                    }}
                  />
                  <div
                    aria-hidden="true"
                    className="pointer-events-none absolute bg-black/65"
                    style={{
                      left: imageRect.x,
                      top: cropBoxPx.top,
                      width: Math.max(0, cropBoxPx.left - imageRect.x),
                      height: cropBoxPx.height,
                    }}
                  />
                  <div
                    aria-hidden="true"
                    className="pointer-events-none absolute bg-black/65"
                    style={{
                      left: cropBoxPx.left + cropBoxPx.width,
                      top: cropBoxPx.top,
                      width: Math.max(
                        0,
                        imageRect.x +
                          imageRect.width -
                          (cropBoxPx.left + cropBoxPx.width)
                      ),
                      height: cropBoxPx.height,
                    }}
                  />

                  {/* Active Crop Box */}
                  <div
                    data-testid="crop-box"
                    onPointerDown={(e) => beginDrag(e, 'move')}
                    style={{
                      left: cropBoxPx.left,
                      top: cropBoxPx.top,
                      width: cropBoxPx.width,
                      height: cropBoxPx.height,
                      cursor: buildAdaptiveCursorCss('move', cursorTone),
                    }}
                    className="absolute border-2 border-orange-500 shadow-[0_0_0_1px_rgba(0,0,0,0.85),inset_0_0_0_1px_rgba(255,255,255,0.45)]"
                  >
                    {/* Rule of thirds guides */}
                    <span
                      aria-hidden="true"
                      className="pointer-events-none absolute inset-y-0 left-1/3 w-px bg-white/50 shadow-[0_0_1px_rgba(0,0,0,0.9)]"
                    />
                    <span
                      aria-hidden="true"
                      className="pointer-events-none absolute inset-y-0 left-2/3 w-px bg-white/50 shadow-[0_0_1px_rgba(0,0,0,0.9)]"
                    />
                    <span
                      aria-hidden="true"
                      className="pointer-events-none absolute inset-x-0 top-1/3 h-px bg-white/50 shadow-[0_0_1px_rgba(0,0,0,0.9)]"
                    />
                    <span
                      aria-hidden="true"
                      className="pointer-events-none absolute inset-x-0 top-2/3 h-px bg-white/50 shadow-[0_0_1px_rgba(0,0,0,0.9)]"
                    />

                    {/* 8 resize handles */}
                    {handles.map((h) => (
                      <button
                        key={h.kind}
                        type="button"
                        aria-label={`Ajustar borda ${h.kind}`}
                        onPointerDown={(e) => beginDrag(e, h.kind)}
                        style={{
                          cursor: buildAdaptiveCursorCss(
                            h.cursorShape,
                            cursorTone
                          ),
                        }}
                        className={clsx(
                          'absolute flex h-5 w-5 items-center justify-center rounded-full border border-orange-500 bg-[#0b0a0d] shadow-md',
                          h.posClass
                        )}
                      >
                        <span className="h-2 w-2 rounded-full bg-orange-400" />
                      </button>
                    ))}
                  </div>
                </>
              ) : null}
            </div>

            {/* Quick Presets & Rotate Toolbar */}
            <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  disabled={submitting}
                  onClick={() => {
                    setRotateDeg((prev) => ((prev + 90) % 360) as RotateDeg);
                    setCrop({ x: 0.08, y: 0.08, width: 0.84, height: 0.84 });
                  }}
                  className="otzi-pressable otzi-hover-surface inline-flex items-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.04] px-3 py-1.5 text-xs font-semibold text-stone-200"
                >
                  <RotateCw className="h-3.5 w-3.5 text-orange-400" />
                  <span className="tabular-nums">Girar ({rotateDeg}°)</span>
                </button>

                {[
                  { label: 'Inteira', rect: FULL_CROP },
                  {
                    label: 'Foco 70%',
                    rect: { x: 0.15, y: 0.15, width: 0.7, height: 0.7 },
                  },
                  {
                    label: '1:1',
                    rect: aspectCrop(1, effectiveW, effectiveH),
                  },
                  {
                    label: '3:4',
                    rect: aspectCrop(3 / 4, effectiveW, effectiveH),
                  },
                ].map((preset) => (
                  <button
                    key={preset.label}
                    type="button"
                    disabled={submitting}
                    onClick={() => setCrop(preset.rect)}
                    className="otzi-pressable otzi-hover-surface rounded-xl border border-white/[0.08] bg-white/[0.03] px-2.5 py-1.5 text-[11px] font-semibold text-stone-300"
                  >
                    {preset.label}
                  </button>
                ))}
              </div>

              <span className="text-[11px] tabular-nums text-stone-400">
                Área: {Math.round(crop.width * 100)}% ×{' '}
                {Math.round(crop.height * 100)}%
              </span>
            </div>
          </div>

          {/* Footer Actions */}
          <div className="safe-bottom flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-white/[0.08] bg-[#0c0b0f] px-4 py-3 sm:px-6">
            <button
              type="button"
              disabled={submitting}
              onClick={onUseFull}
              className="otzi-pressable otzi-hover-surface inline-flex min-h-[42px] items-center justify-center gap-1.5 rounded-xl border border-white/[0.12] bg-white/[0.04] px-4 text-xs font-semibold text-stone-200 disabled:opacity-50"
            >
              <Maximize2 className="h-3.5 w-3.5 text-stone-400" />
              <span>Usar foto inteira</span>
            </button>

            <button
              type="button"
              disabled={submitting}
              onClick={() => onConfirmCrop(crop, rotateDeg)}
              className="otzi-pressable otzi-hover-lift inline-flex min-h-[42px] flex-1 items-center justify-center gap-2 rounded-xl bg-[#ea580c] px-5 text-xs font-semibold text-white shadow-[0_6px_20px_-6px_rgba(234,88,12,0.75)] disabled:opacity-60 sm:flex-initial sm:text-sm"
            >
              <Check className="h-4 w-4" />
              <span>{submitting ? 'Recortando…' : 'Aplicar recorte'}</span>
            </button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
