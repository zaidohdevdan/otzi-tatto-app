import clsx from 'clsx';

export type OtziLogoSize = 'sm' | 'md' | 'lg' | 'xl';

export interface OtziLogoProps {
  size?: OtziLogoSize;
  showAura?: boolean;
  className?: string;
}

const SIZE_CLASSES: Record<OtziLogoSize, { ring: string; box: string }> = {
  sm: { ring: 'h-9 w-9', box: 'h-7 w-7' },
  md: { ring: 'h-12 w-12', box: 'h-10 w-10' },
  lg: { ring: 'h-18 w-18 sm:h-20 sm:w-20', box: 'h-15 w-15 sm:h-17 sm:w-17' },
  xl: { ring: 'h-22 w-22 sm:h-26 sm:w-26', box: 'h-18 w-18 sm:h-22 sm:w-22' },
};

export function OtziLogo({
  size = 'lg',
  showAura = true,
  className,
}: OtziLogoProps) {
  const dims = SIZE_CLASSES[size];

  return (
    <div
      className={clsx(
        'relative inline-flex items-center justify-center',
        dims.ring,
        className
      )}
    >
      {showAura ? (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute -inset-3 rounded-full bg-[radial-gradient(circle,rgba(234,88,12,0.14)_0%,rgba(220,38,38,0.05)_55%,transparent_72%)]"
        />
      ) : null}

      <div
        className={clsx(
          'relative flex items-center justify-center rounded-full border border-white/[0.08] bg-black/40 shadow-[0_4px_20px_-4px_rgba(0,0,0,0.8)]',
          dims.ring
        )}
      >
        <div
          className={clsx(
            'flex items-center justify-center overflow-hidden rounded-full border border-white/[0.12] bg-[#f7f6f2]',
            dims.box
          )}
        >
          <img
            src="/icons/icon-512.png"
            alt="Emblema Ötzi Tattoo"
            className="h-[90%] w-[90%] object-contain"
            draggable={false}
          />
        </div>
      </div>
    </div>
  );
}
