import { useRef, useState } from 'react';
import { MoveHorizontal } from 'lucide-react';
import clsx from 'clsx';
import { CanvasSurface } from '@/lib/types';

export interface BeforeAfterCompareProps {
  originalUrl: string;
  stencilUrl: string;
  surface: CanvasSurface;
}

/**
 * Zero-layout GPU comparison slider powered by CSS `clip-path: inset(...)`
 * and pointer capture for silky 60fps finger/mouse tracking.
 */
export function BeforeAfterCompare({
  originalUrl,
  stencilUrl,
  surface,
}: BeforeAfterCompareProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [splitPct, setSplitPct] = useState(55);
  const [dragging, setDragging] = useState(false);

  const updateFromClientX = (clientX: number) => {
    const el = containerRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0) return;
    const pct = ((clientX - rect.left) / rect.width) * 100;
    setSplitPct(Math.max(4, Math.min(96, Math.round(pct * 10) / 10)));
  };

  // Preserve both spans while smoothly blurring/dimming the side outside the selected drag focus.
  const decalqueFocused = splitPct >= 40;
  const originalFocused = splitPct <= 60;

  return (
    <div
      ref={containerRef}
      data-testid="before-after-compare"
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId);
        setDragging(true);
        updateFromClientX(e.clientX);
      }}
      onPointerMove={(e) => {
        if (!dragging) return;
        updateFromClientX(e.clientX);
      }}
      onPointerUp={(e) => {
        if (e.currentTarget.hasPointerCapture(e.pointerId)) {
          e.currentTarget.releasePointerCapture(e.pointerId);
        }
        setDragging(false);
      }}
      onPointerCancel={() => setDragging(false)}
      style={{ touchAction: 'none' }}
      className="relative h-full w-full select-none overflow-hidden cursor-ew-resize"
    >
      {/* Bottom Layer: Original Reference */}
      <img
        src={originalUrl}
        alt="Imagem original de referência"
        draggable={false}
        className="pointer-events-none h-full w-full object-contain bg-[#111013]"
      />

      {/* Top Layer: Clipped 1-Bit Stencil */}
      <div
        className={clsx(
          'pointer-events-none absolute inset-0 flex items-center justify-center',
          surface === 'carbon'
            ? 'bg-[#f4f0fb]'
            : surface === 'darkroom'
              ? 'bg-[#121318]'
              : 'bg-white'
        )}
        style={{ clipPath: `inset(0 ${100 - splitPct}% 0 0)` }}
      >
        <img
          src={stencilUrl}
          alt="Decalque refinado"
          draggable={false}
          className={clsx(
            'h-full w-full object-contain',
            surface === 'darkroom' && 'invert'
          )}
        />
        {surface === 'carbon' ? (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 bg-[#4c1d95] mix-blend-screen"
          />
        ) : null}
      </div>

      {/* Focus-aware Comparison Labels (blur non-selected side smoothly per emil-design-eng) */}
      <span
        data-testid="compare-label-decalque"
        data-focused={decalqueFocused ? 'true' : 'false'}
        style={{
          filter: decalqueFocused ? 'blur(0px)' : 'blur(2.5px)',
          opacity: decalqueFocused ? 1 : 0.35,
          transform: decalqueFocused ? 'scale(1)' : 'scale(0.95)',
          transition:
            'filter 180ms var(--ease-out), opacity 180ms ease, transform 180ms var(--ease-out), border-color 180ms ease',
        }}
        className={clsx(
          'pointer-events-none absolute left-2.5 top-2.5 z-10 rounded-full border px-2 py-0.5 text-[9.5px] font-semibold uppercase tracking-wider backdrop-blur-xs min-[375px]:left-3 min-[375px]:top-3 min-[375px]:px-2.5 min-[375px]:py-1 min-[375px]:text-[10px]',
          decalqueFocused
            ? 'border-orange-500/45 bg-black/80 text-[#faf7f2]'
            : 'border-white/10 bg-black/45 text-stone-400'
        )}
      >
        Decalque
      </span>
      <span
        data-testid="compare-label-original"
        data-focused={originalFocused ? 'true' : 'false'}
        style={{
          filter: originalFocused ? 'blur(0px)' : 'blur(2.5px)',
          opacity: originalFocused ? 1 : 0.35,
          transform: originalFocused ? 'scale(1)' : 'scale(0.95)',
          transition:
            'filter 180ms var(--ease-out), opacity 180ms ease, transform 180ms var(--ease-out), border-color 180ms ease',
        }}
        className={clsx(
          'pointer-events-none absolute right-2.5 top-2.5 z-10 rounded-full border px-2 py-0.5 text-[9.5px] font-semibold uppercase tracking-wider backdrop-blur-xs min-[375px]:right-3 min-[375px]:top-3 min-[375px]:px-2.5 min-[375px]:py-1 min-[375px]:text-[10px]',
          originalFocused
            ? 'border-orange-500/45 bg-black/80 text-[#faf7f2]'
            : 'border-white/10 bg-black/45 text-stone-400'
        )}
      >
        Original
      </span>

      {/* Glowing Divider Handle */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-y-0 w-0.5 bg-orange-500 shadow-[0_0_14px_rgba(234,88,12,0.9)]"
        style={{ left: `${splitPct}%` }}
      >
        <div className="absolute left-1/2 top-1/2 flex h-9 w-9 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full border border-orange-300/60 bg-[#0d0c0f]/95 text-orange-400 shadow-lg">
          <MoveHorizontal className="h-4 w-4" />
        </div>
      </div>
    </div>
  );
}
