import React, { useId } from 'react';
import { View } from 'react-native';
import Svg, {
  Circle,
  Defs,
  G,
  Line,
  Path,
  RadialGradient,
  Rect,
  Stop,
} from 'react-native-svg';

export interface StudioBackdropProps {
  variant?: 'hero' | 'subtle' | 'intimate';
}

const RAIL_TICKS_Y = [120, 180, 240, 300, 360, 420, 480, 540, 600, 660, 720];

/**
 * Full-bleed atmospheric vector backdrop featuring a molten-ember studio glow,
 * fine stencil alignment crosshairs, registration brackets, and millimeter ticks,
 * or a serene candlelit obsidian canvas when variant="intimate".
 */
export function StudioBackdrop({ variant = 'subtle' }: StudioBackdropProps) {
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, '');
  const emberId = `ember-${uid}`;
  const glowId = `glow-${uid}`;
  const isHero = variant === 'hero';
  const isIntimate = variant === 'intimate';

  return (
    <View pointerEvents="none" className="absolute inset-0 bg-[#070607]">
      <Svg
        width="100%"
        height="100%"
        viewBox="0 0 400 840"
        preserveAspectRatio="xMidYMid slice"
      >
        <Defs>
          <RadialGradient
            id={emberId}
            cx="50%"
            cy={isIntimate ? '38%' : isHero ? '43%' : '14%'}
            fx="50%"
            fy={isIntimate ? '38%' : isHero ? '43%' : '14%'}
            r={isIntimate ? '54%' : isHero ? '58%' : '62%'}
            rx={isIntimate ? '54%' : isHero ? '58%' : '62%'}
            ry={isIntimate ? '34%' : isHero ? '36%' : '26%'}
          >
            <Stop
              offset="0%"
              stopColor={isIntimate ? '#b91c1c' : '#ea580c'}
              stopOpacity={isIntimate ? 0.18 : isHero ? 0.2 : 0.11}
            />
            <Stop
              offset="48%"
              stopColor={isIntimate ? '#7f1d1d' : '#9a3412'}
              stopOpacity={isIntimate ? 0.08 : isHero ? 0.08 : 0.04}
            />
            <Stop offset="100%" stopColor="#070607" stopOpacity={0} />
          </RadialGradient>
          <RadialGradient
            id={glowId}
            cx={isIntimate ? '50%' : '15%'}
            cy={isIntimate ? '82%' : '88%'}
            fx={isIntimate ? '50%' : '15%'}
            fy={isIntimate ? '82%' : '88%'}
            r="55%"
            rx="55%"
            ry="32%"
          >
            <Stop
              offset="0%"
              stopColor={isIntimate ? '#dc2626' : '#fb923c'}
              stopOpacity={isIntimate ? 0.06 : 0.07}
            />
            <Stop offset="100%" stopColor="#070607" stopOpacity={0} />
          </RadialGradient>
        </Defs>

        <Rect x={0} y={0} width={400} height={840} fill="#070607" />
        <Rect x={0} y={0} width={400} height={840} fill={`url(#${emberId})`} />
        <Rect x={0} y={0} width={400} height={840} fill={`url(#${glowId})`} />

        {isIntimate ? (
          <G>
            <Circle
              cx={200}
              cy={320}
              r={142}
              fill="none"
              stroke="#dc2626"
              strokeOpacity={0.08}
              strokeWidth={1}
            />
            <Circle
              cx={200}
              cy={320}
              r={194}
              fill="none"
              stroke="#f5efe6"
              strokeOpacity={0.04}
              strokeWidth={1}
            />
          </G>
        ) : (
          <>
            {/* Architectural registration grid */}
            <G stroke="#faf7f2" strokeOpacity={0.04} strokeWidth={1}>
              <Line x1={24} y1={0} x2={24} y2={840} />
              <Line x1={376} y1={0} x2={376} y2={840} />
              {isHero ? (
                <G>
                  <Line x1={200} y1={140} x2={200} y2={620} />
                  <Line x1={24} y1={360} x2={376} y2={360} />
                  <Circle cx={200} cy={360} r={148} fill="none" />
                  <Circle cx={200} cy={360} r={186} fill="none" />
                </G>
              ) : null}
            </G>

            {/* Subtle millimeter rule ticks along outer studio rails */}
            <G stroke="#faf7f2" strokeOpacity={0.09} strokeWidth={1}>
              {RAIL_TICKS_Y.flatMap((y) => [
                <Line
                  key={`l-${y}`}
                  x1={24}
                  y1={y}
                  x2={y % 120 === 0 ? 33 : 29}
                  y2={y}
                />,
                <Line
                  key={`r-${y}`}
                  x1={y % 120 === 0 ? 367 : 371}
                  y1={y}
                  x2={376}
                  y2={y}
                />,
              ])}
            </G>

            {/* Diagonal corner registration L-brackets */}
            <G
              stroke="#ea580c"
              strokeOpacity={0.28}
              strokeWidth={1.25}
              fill="none"
            >
              <Path d="M 16 44 L 16 26 L 34 26" />
              <Path d="M 384 796 L 384 814 L 366 814" />
            </G>
          </>
        )}
      </Svg>
    </View>
  );
}
