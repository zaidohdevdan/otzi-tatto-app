import React, { useEffect } from 'react';
import { StencilParams, StencilResult } from '@/lib/types';

export type StudioTab = 'refine' | 'adjust' | 'eraser';

interface UseStudioShortcutsOptions {
  params: StencilParams;
  stencil: StencilResult | null;
  onChangeParams: (next: StencilParams) => void;
  setCompareMode: React.Dispatch<React.SetStateAction<boolean>>;
  setActiveTab: React.Dispatch<React.SetStateAction<StudioTab>>;
}

export function useStudioShortcuts({
  params,
  stencil,
  onChangeParams,
  setCompareMode,
  setActiveTab,
}: UseStudioShortcutsOptions) {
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
  }, [params, stencil, onChangeParams, setCompareMode, setActiveTab]);
}
