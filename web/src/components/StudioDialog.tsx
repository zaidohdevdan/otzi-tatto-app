import React from 'react';
import { Drawer } from 'vaul';
import { X } from 'lucide-react';

export interface StudioDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  eyebrow?: string;
  description?: string;
  children: React.ReactNode;
}

/**
 * Adaptive native-feel bottom sheet / modal powered by Vaul with momentum
 * drag-to-dismiss, safe-area inset bottom padding, and accessible headings.
 */
export function StudioDialog({
  open,
  onOpenChange,
  title,
  eyebrow,
  description,
  children,
}: StudioDialogProps) {
  return (
    <Drawer.Root open={open} onOpenChange={onOpenChange}>
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 z-40 bg-black/75 backdrop-blur-xs" />
        <Drawer.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto flex max-h-[90dvh] w-full max-w-xl flex-col overflow-hidden rounded-t-3xl border border-white/[0.1] bg-[#0d0c0f] text-[#faf7f2] shadow-2xl outline-none md:bottom-auto md:top-1/2 md:max-h-[86dvh] md:-translate-y-1/2 md:rounded-3xl">
          {/* Drag pill on mobile */}
          <div className="mx-auto mt-3 h-1.5 w-11 shrink-0 rounded-full bg-zinc-700/80 md:hidden" />

          <div className="flex items-start justify-between gap-3 border-b border-white/[0.06] px-4 pb-3 pt-3.5 sm:gap-4 sm:px-5 sm:pb-3.5 sm:pt-4">
            <div className="min-w-0 flex-1">
              {eyebrow ? (
                <p className="truncate text-[10px] font-semibold uppercase tracking-[0.2em] text-zinc-400 sm:tracking-[0.22em]">
                  {eyebrow}
                </p>
              ) : null}
              <Drawer.Title className="mt-0.5 font-display text-2xl tracking-wider text-[#faf7f2]">
                {title}
              </Drawer.Title>
              {description ? (
                <Drawer.Description className="mt-0.5 text-xs leading-relaxed text-zinc-400">
                  {description}
                </Drawer.Description>
              ) : (
                <Drawer.Description className="sr-only">
                  {title}
                </Drawer.Description>
              )}
            </div>

            <button
              type="button"
              onClick={() => onOpenChange(false)}
              aria-label={`Fechar ${title}`}
              className="otzi-pressable otzi-hover-surface inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-white/[0.08] bg-white/[0.03] text-zinc-300 sm:h-10 sm:w-10"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="studio-scroll safe-bottom flex-1 px-4 py-3.5 sm:px-5 sm:py-4">
            {children}
          </div>
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  );
}
