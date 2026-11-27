import { useId } from 'react';

export interface StudioBackdropProps {
  variant?: 'hero' | 'subtle' | 'intimate';
}

const RAIL_TICKS_Y = [120, 180, 240, 300, 360, 420, 480, 540, 600, 660, 720];

/**
 * Full-bleed darkroom studio backdrop with radial molten-ember glow and fine
 * stencil registration marks. Pure SVG & CSS — zero layout cost.
 */
export function StudioBackdrop({ variant = 'subtle' }: StudioBackdropProps) {
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, '');
  const emberId = `ember-${uid}`;
  const glowId = `glow-${uid}`;
  const isHero = variant === 'hero';
  const isIntimate = variant === 'intimate';

  return (
    <div
      aria-hidden="true"
      className="pointer-events-none fixed inset-0 overflow-hidden bg-[#070607]"
    >
      <svg
        className="h-full w-full"
        viewBox="0 0 1200 840"
        preserveAspectRatio="xMidYMid slice"
      >
        <defs>
          <radialGradient
            id={emberId}
            cx="50%"
            cy={isIntimate ? '38%' : isHero ? '42%' : '18%'}
            r={isIntimate ? '52%' : '58%'}
          >
            <stop
              offset="0%"
              stopColor={isIntimate ? '#b91c1c' : '#ea580c'}
              stopOpacity={isIntimate ? 0.16 : isHero ? 0.18 : 0.1}
            />
            <stop
              offset="50%"
              stopColor={isIntimate ? '#7f1d1d' : '#9a3412'}
              stopOpacity={isIntimate ? 0.06 : 0.04}
            />
            <stop offset="100%" stopColor="#070607" stopOpacity={0} />
          </radialGradient>
          <radialGradient id={glowId} cx="20%" cy="85%" r="48%">
            <stop offset="0%" stopColor="#fb923c" stopOpacity={0.05} />
            <stop offset="100%" stopColor="#070607" stopOpacity={0} />
          </radialGradient>
        </defs>

        <rect x={0} y={0} width={1200} height={840} fill="#070607" />
        <rect x={0} y={0} width={1200} height={840} fill={`url(#${emberId})`} />
        <rect x={0} y={0} width={1200} height={840} fill={`url(#${glowId})`} />

        {isIntimate ? (
          <g>
            <circle
              cx={600}
              cy={340}
              r={210}
              fill="none"
              stroke="#dc2626"
              strokeOpacity={0.07}
              strokeWidth={1}
            />
            <circle
              cx={600}
              cy={340}
              r={310}
              fill="none"
              stroke="#faf7f2"
              strokeOpacity={0.035}
              strokeWidth={1}
            />
          </g>
        ) : (
          <>
            <g stroke="#faf7f2" strokeOpacity={0.035} strokeWidth={1}>
              <line x1={48} y1={0} x2={48} y2={840} />
              <line x1={1152} y1={0} x2={1152} y2={840} />
            </g>
            <g stroke="#faf7f2" strokeOpacity={0.08} strokeWidth={1}>
              {RAIL_TICKS_Y.map((y) => (
                <g key={y}>
                  <line x1={48} y1={y} x2={y % 120 === 0 ? 58 : 53} y2={y} />
                  <line
                    x1={y % 120 === 0 ? 1142 : 1147}
                    y1={y}
                    x2={1152}
                    y2={y}
                  />
                </g>
              ))}
            </g>
            <g
              stroke="#ea580c"
              strokeOpacity={0.22}
              strokeWidth={1.25}
              fill="none"
            >
              <path d="M 28 52 L 28 28 L 52 28" />
              <path d="M 1172 788 L 1172 812 L 1148 812" />
            </g>
          </>
        )}
      </svg>
    </div>
  );
}
