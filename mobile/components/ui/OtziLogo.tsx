import React, { useId } from 'react';
import { Image, ImageSourcePropType, View, ViewProps } from 'react-native';
import Svg, { Circle, Defs, RadialGradient, Stop } from 'react-native-svg';
import { cn } from '@/lib/utils';

const OTZI_LOGO_SOURCE =
  require('../../assets/icon.png') as ImageSourcePropType;

export type OtziLogoSize = 'sm' | 'md' | 'lg' | 'xl';

export interface OtziLogoProps extends ViewProps {
  size?: OtziLogoSize;
  showAura?: boolean;
  className?: string;
}

const SIZE_MAP: Record<
  OtziLogoSize,
  { box: number; ring: number; aura: number }
> = {
  sm: { box: 44, ring: 54, aura: 78 },
  md: { box: 68, ring: 80, aura: 116 },
  lg: { box: 100, ring: 116, aura: 168 },
  xl: { box: 138, ring: 158, aura: 230 },
};

/**
 * Circular atelier medallion displaying the bespoke Ötzi Tattoo emblem
 * on its signature warm ivory field with a crimson-obsidian seal and glow.
 */
export function OtziLogo({
  size = 'lg',
  showAura = true,
  className,
  ...props
}: OtziLogoProps) {
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, '');
  const auraId = `otzi-logo-aura-${uid}`;
  const dims = SIZE_MAP[size];

  return (
    <View
      className={cn('items-center justify-center', className)}
      style={{ width: dims.ring, height: dims.ring }}
      {...props}
    >
      {showAura ? (
        <View
          pointerEvents="none"
          style={{
            position: 'absolute',
            width: dims.aura,
            height: dims.aura,
          }}
        >
          <Svg width="100%" height="100%" viewBox="0 0 200 200">
            <Defs>
              <RadialGradient
                id={auraId}
                cx="50%"
                cy="50%"
                fx="50%"
                fy="50%"
                r="50%"
              >
                <Stop offset="0%" stopColor="#dc2626" stopOpacity={0.28} />
                <Stop offset="58%" stopColor="#7f1d1d" stopOpacity={0.12} />
                <Stop offset="100%" stopColor="#070607" stopOpacity={0} />
              </RadialGradient>
            </Defs>
            <Circle cx={100} cy={100} r={100} fill={`url(#${auraId})`} />
          </Svg>
        </View>
      ) : null}

      <View
        className="items-center justify-center rounded-full border border-red-500/35"
        style={{ width: dims.ring, height: dims.ring }}
      >
        <View
          className="items-center justify-center overflow-hidden rounded-full border border-red-700/60 bg-[#f7f6f2]"
          style={{ width: dims.box, height: dims.box }}
        >
          <Image
            source={OTZI_LOGO_SOURCE}
            resizeMode="contain"
            style={{ width: dims.box * 0.94, height: dims.box * 0.94 }}
            accessibilityLabel="Emblema Ötzi Tattoo"
          />
        </View>
      </View>
    </View>
  );
}
