import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  Camera,
  Crown,
  Download,
  Headset,
  ImagePlus,
  Lock,
  Upload,
  User as UserIcon,
} from 'lucide-react';
import clsx from 'clsx';
import { OtziLogo } from '@/components/OtziLogo';
import { StudioBackdrop } from '@/components/StudioBackdrop';
import type { LegalDoc } from '@/features/legal/LegalDrawer';
import { STUDIO_DEMO_SAMPLES, StudioDemoSample } from '@/lib/demoSamples';
import { AuthUser, PlanTier } from '@/lib/types';

export interface HomeCaptureProps {
  planTier: PlanTier;
  user: AuthUser | null;
  capturing: boolean;
  error: string | null;
  canInstallPwa: boolean;
  onInstallPwa: () => void;
  onOpenAuth: () => void;
  onOpenPaywall: () => void;
  onOpenSac: () => void;
  onOpenLegal: (doc: LegalDoc) => void;
  onSelectFile: (file: File) => void;
  onSelectSample: (sample: StudioDemoSample) => void;
}

function SampleThumb({ sample }: { sample: StudioDemoSample }) {
  return (
    <div className="relative aspect-[4/3] w-full overflow-hidden rounded-lg border border-white/10 bg-[#161419]">
      <img
        src={sample.imageUrl}
        alt={sample.alt}
        loading="lazy"
        decoding="async"
        className="h-full w-full object-cover object-center transition-transform duration-300 group-hover:scale-105"
      />
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 bg-gradient-to-t from-black/45 via-transparent to-black/10"
      />
    </div>
  );
}

export function HomeCapture({
  planTier,
  user,
  capturing,
  error,
  canInstallPwa,
  onInstallPwa,
  onOpenAuth,
  onOpenPaywall,
  onOpenSac,
  onOpenLegal,
  onSelectFile,
  onSelectSample,
}: HomeCaptureProps) {
  const galleryInputRef = useRef<HTMLInputElement | null>(null);
  const cameraInputRef = useRef<HTMLInputElement | null>(null);
  const [dragActive, setDragActive] = useState(false);

  const handleFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (file) onSelectFile(file);
  };

  const handleDrop = useCallback(
    (e: React.DragEvent<HTMLDivElement>) => {
      e.preventDefault();
      e.stopPropagation();
      setDragActive(false);
      const file = e.dataTransfer.files?.[0];
      if (file) onSelectFile(file);
    },
    [onSelectFile]
  );

  // Support Ctrl+V / Cmd+V instant image paste anywhere on the capture sanctuary.
  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      const items = e.clipboardData?.items;
      if (!items) return;
      for (const item of items) {
        if (item.type.startsWith('image/')) {
          const blob = item.getAsFile();
          if (blob) {
            e.preventDefault();
            onSelectFile(blob);
            return;
          }
        }
      }
    };
    window.addEventListener('paste', onPaste);
    return () => window.removeEventListener('paste', onPaste);
  }, [onSelectFile]);

  const firstName = user?.name?.trim().split(/\s+/)[0] || '';

  return (
    <div className="relative flex min-h-[100svh] flex-col justify-between overflow-x-hidden bg-[#070607] px-3 pb-5 pt-3 min-[375px]:px-4 sm:px-8">
      <StudioBackdrop variant="intimate" />

      {/* Hidden inputs for camera & file gallery */}
      <input
        ref={cameraInputRef}
        type="file"
        accept="image/jpeg,image/png,image/webp,image/gif"
        capture="environment"
        onChange={handleFileChange}
        className="sr-only"
        aria-label="Input de câmera"
      />
      <input
        ref={galleryInputRef}
        type="file"
        accept="image/jpeg,image/png,image/webp,image/gif"
        onChange={handleFileChange}
        className="sr-only"
        aria-label="Input de arquivo de imagem"
      />

      {/* Top Studio Header */}
      <header className="safe-top relative z-10 mx-auto flex w-full max-w-4xl items-center justify-between gap-1.5 min-[375px]:gap-2">
        <div className="flex shrink-0 items-center gap-1.5 whitespace-nowrap sm:gap-2">
          <span className="h-1.5 w-1.5 rounded-full bg-orange-500/90" />
          <span className="text-[10px] font-semibold uppercase tracking-[0.18em] text-stone-300 min-[375px]:tracking-[0.22em] sm:tracking-[0.24em]">
            <span className="sm:hidden">ATELIÊ</span>
            <span className="hidden sm:inline">ATELIÊ DIGITAL PWA</span>
          </span>
        </div>

        <div className="flex min-w-0 flex-wrap items-center justify-end gap-1 min-[350px]:flex-nowrap min-[375px]:gap-1.5 sm:gap-2">
          {canInstallPwa ? (
            <button
              type="button"
              onClick={onInstallPwa}
              aria-label="Instalar aplicativo"
              className="otzi-pressable otzi-hover-surface inline-flex min-h-[34px] items-center gap-1.5 whitespace-nowrap rounded-full border border-white/[0.08] bg-white/[0.03] px-2 py-1 text-[11px] font-medium text-stone-200 min-[375px]:px-2.5 sm:min-h-[36px] sm:px-3"
            >
              <Download className="h-3.5 w-3.5 text-orange-400" />
              <span className="hidden min-[410px]:inline sm:hidden">
                Instalar
              </span>
              <span className="hidden sm:inline">Instalar App</span>
            </button>
          ) : null}

          <button
            type="button"
            onClick={onOpenSac}
            aria-label="Abrir suporte e verificação de pagamento"
            className="otzi-pressable otzi-hover-surface inline-flex min-h-[34px] items-center gap-1.5 whitespace-nowrap rounded-full border border-white/[0.08] bg-[#111014] px-2 py-1 text-[11px] font-medium text-stone-300 min-[375px]:px-2.5 sm:min-h-[36px] sm:px-3"
          >
            <Headset className="h-3.5 w-3.5 text-stone-400" />
            <span>SAC</span>
          </button>

          <button
            type="button"
            onClick={onOpenAuth}
            aria-label={user ? `Conta ${firstName}` : 'Entrar ou criar conta'}
            className="otzi-pressable otzi-hover-surface inline-flex min-h-[34px] items-center gap-1.5 whitespace-nowrap rounded-full border border-white/[0.08] bg-[#111014] px-2 py-1 text-[11px] font-semibold text-stone-200 min-[375px]:px-2.5 sm:min-h-[36px] sm:px-3"
          >
            <UserIcon className="h-3.5 w-3.5 text-stone-400" />
            <span className="max-w-[68px] truncate min-[375px]:max-w-[84px] sm:max-w-none">
              {user ? firstName : 'Entrar'}
            </span>
          </button>

          <button
            type="button"
            onClick={onOpenPaywall}
            aria-label={`Plano atual ${planTier}, abrir planos`}
            className="otzi-pressable inline-flex min-h-[34px] items-center gap-1.5 whitespace-nowrap rounded-full border border-orange-500/40 bg-[#19120e] px-2 py-1 text-[11px] font-bold uppercase tracking-wider text-orange-300 min-[375px]:px-2.5 sm:min-h-[36px] sm:px-3"
          >
            {planTier === 'pro' ? (
              <Crown className="h-3.5 w-3.5 text-orange-400" />
            ) : (
              <Lock className="h-3.5 w-3.5 text-orange-400" />
            )}
            <span>
              {planTier === 'demo' ? (
                <>
                  <span className="sm:hidden">Assinar</span>
                  <span className="hidden sm:inline">DEMO · Assinar</span>
                </>
              ) : (
                planTier.toUpperCase()
              )}
            </span>
          </button>
        </div>
      </header>

      {/* Center Sanctuary Hero + Dropzone */}
      <main className="relative z-10 mx-auto my-auto flex w-full max-w-2xl flex-col items-center py-2 text-center sm:py-6">
        <div className="otzi-hero-enter flex flex-col items-center">
          <OtziLogo size="xl" showAura />

          <h1 className="mt-3 font-display text-[40px] leading-none tracking-[0.16em] text-[#faf7f2] sm:mt-4 sm:text-6xl">
            ÖTZI TATTOO
          </h1>

          <p className="mt-1.5 max-w-sm text-xs leading-relaxed text-stone-400 sm:mt-2 sm:text-sm">
            Fidelidade máxima ao seu traço original. Do celular para o decalque
            em segundos.
          </p>
        </div>

        {error ? (
          <div
            role="alert"
            className="mt-3.5 w-full max-w-lg rounded-xl border border-red-600/50 bg-red-950/50 px-3.5 py-2.5 text-xs font-medium text-red-200 sm:mt-4"
          >
            {error}
          </div>
        ) : null}

        {/* Interactive Sanctuary Dropzone & Primary CTAs */}
        <div
          onDragOver={(e) => {
            e.preventDefault();
            setDragActive(true);
          }}
          onDragLeave={(e) => {
            e.preventDefault();
            setDragActive(false);
          }}
          onDrop={handleDrop}
          className={clsx(
            'studio-panel mt-4 w-full max-w-lg rounded-2xl p-3 sm:mt-6 sm:p-5 transition-[border-color,transform] duration-200',
            dragActive && 'border-orange-500/80 scale-[1.01]'
          )}
        >
          {/* Desktop drag & drop area */}
          <div
            className={clsx(
              'mb-3 hidden sm:flex flex-col items-center justify-center rounded-xl border border-dashed px-4 py-5 transition-colors duration-150',
              dragActive
                ? 'border-orange-500 bg-orange-950/20 text-orange-200'
                : 'border-white/[0.1] bg-white/[0.02] text-stone-400'
            )}
          >
            <Upload className="mb-1.5 h-4 w-4 text-orange-400" />
            <p className="text-xs font-medium text-stone-300">
              Arraste sua arte aqui ou cole com{' '}
              <kbd className="rounded border border-white/15 bg-black/40 px-1.5 py-0.5 font-mono text-[10px] text-stone-300">
                Ctrl+V
              </kbd>
            </p>
            <p className="mt-0.5 text-[10.5px] text-stone-500">
              JPG, PNG ou WebP · até 10 MB · com recorte antes do estúdio
            </p>
          </div>

          {/* 2 Tactile Action Buttons */}
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 sm:gap-2.5">
            <button
              type="button"
              disabled={capturing}
              onClick={() => cameraInputRef.current?.click()}
              className="otzi-pressable otzi-hover-lift inline-flex min-h-[48px] items-center justify-center gap-2 rounded-xl bg-[#ea580c] px-4 py-2.5 text-sm font-semibold text-white shadow-[0_6px_20px_-6px_rgba(234,88,12,0.65)] disabled:opacity-60"
            >
              <Camera className="h-4 w-4" />
              <span>{capturing ? 'Abrindo…' : 'Tirar foto da arte'}</span>
            </button>

            <button
              type="button"
              disabled={capturing}
              onClick={() => galleryInputRef.current?.click()}
              className="otzi-pressable otzi-hover-surface inline-flex min-h-[48px] items-center justify-center gap-2 rounded-xl border border-white/[0.1] bg-[#141217] px-4 py-2.5 text-sm font-semibold text-[#faf7f2] disabled:opacity-60"
            >
              <ImagePlus className="h-4 w-4 text-stone-300" />
              <span>Escolher arquivo / galeria</span>
            </button>
          </div>
        </div>

        {/* Studio Demo Showcase Gallery (Minimalist 1-tap strip) */}
        <section
          aria-label="Vitrine de exemplos do estúdio"
          className="mt-3.5 w-full max-w-lg text-left sm:mt-5"
        >
          <div className="mb-2 flex items-center justify-between px-1">
            <span className="text-[10.5px] font-semibold uppercase tracking-[0.18em] text-stone-400">
              Exemplos do Estúdio
            </span>
            <span className="text-[10px] font-medium text-stone-500">
              Tattoos reais · 6 estilos
            </span>
          </div>

          <div className="grid grid-cols-3 gap-1.5 min-[375px]:gap-2">
            {STUDIO_DEMO_SAMPLES.map((sample) => (
              <button
                key={sample.id}
                type="button"
                disabled={capturing}
                onClick={() => onSelectSample(sample)}
                aria-label={`Testar exemplo ${sample.title} (${sample.badge})`}
                className="group otzi-pressable otzi-hover-surface otzi-hover-border flex flex-col items-center justify-center rounded-xl border border-white/[0.08] bg-[#111014] p-1.5 text-center transition-colors sm:p-2 disabled:opacity-55"
              >
                <SampleThumb sample={sample} />
                <span className="mt-1.5 block w-full truncate text-[11px] font-semibold text-[#faf7f2] sm:text-xs">
                  {sample.title}
                </span>
                <span className="mt-0.5 block w-full truncate text-[9.5px] font-medium text-stone-400">
                  {sample.badge}
                </span>
              </button>
            ))}
          </div>
        </section>
      </main>

      <footer className="safe-bottom relative z-10 mx-auto mt-3 flex w-full max-w-4xl flex-wrap items-center justify-center gap-x-3 gap-y-1 px-2 pt-2 text-center text-[10px] uppercase tracking-[0.16em] text-stone-500 sm:text-[11px]">
        <span>Ötzi Tattoo · Estúdio Digital PWA</span>
        <span aria-hidden="true" className="text-stone-700">
          ·
        </span>
        <button
          type="button"
          onClick={() => onOpenLegal('privacy')}
          className="underline decoration-stone-700 underline-offset-2 transition-colors hover:text-stone-300"
        >
          Privacidade (LGPD)
        </button>
        <button
          type="button"
          onClick={() => onOpenLegal('terms')}
          className="underline decoration-stone-700 underline-offset-2 transition-colors hover:text-stone-300"
        >
          Termos de Uso
        </button>
      </footer>
    </div>
  );
}
