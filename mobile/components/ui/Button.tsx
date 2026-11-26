import React, { useId } from 'react';
import {
  ActivityIndicator,
  Pressable,
  PressableProps,
  Text as RNText,
  View,
  ViewStyle,
} from 'react-native';
import Svg, { Defs, LinearGradient, Rect, Stop } from 'react-native-svg';
import { cn } from '@/lib/utils';

export type ButtonVariant = 'primary' | 'outline' | 'secondary' | 'ghost';

export interface ButtonProps extends Omit<PressableProps, 'children'> {
  label: string;
  variant?: ButtonVariant;
  loading?: boolean;
  icon?: React.ReactNode;
  className?: string;
  textClassName?: string;
}

const VARIANT_CLASSES: Record<ButtonVariant, string> = {
  primary: 'bg-orange-600 border border-orange-400/60',
  outline: 'bg-[#111116] border border-zinc-700/80 border-t-zinc-600/50',
  secondary: 'bg-[#14141a] border border-zinc-800/90 border-t-zinc-700/45',
  ghost: 'bg-transparent border border-transparent',
};

const PRIMARY_SHADOW_STYLE: ViewStyle = {
  shadowColor: '#ea580c',
  shadowOffset: { width: 0, height: 6 },
  shadowOpacity: 0.35,
  shadowRadius: 12,
  elevation: 6,
};

const TEXT_CLASSES: Record<ButtonVariant, string> = {
  primary: 'text-[#faf7f2] font-sans-bold',
  outline: 'text-[#faf7f2] font-sans-semibold',
  secondary: 'text-[#faf7f2] font-sans-semibold',
  ghost: 'text-zinc-400 font-sans-medium',
};

export function Button({
  label,
  variant = 'primary',
  loading = false,
  disabled = false,
  icon,
  className,
  textClassName,
  accessibilityLabel,
  style,
  ...props
}: ButtonProps) {
  const isDisabled = disabled || loading;
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, '');
  const gradId = `btn-ember-${uid}`;

  const resolvedStyle: PressableProps['style'] =
    variant !== 'primary'
      ? style
      : typeof style === 'function'
        ? (state) => [PRIMARY_SHADOW_STYLE, style(state)]
        : style
          ? [PRIMARY_SHADOW_STYLE, style]
          : PRIMARY_SHADOW_STYLE;

  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel ?? label}
      accessibilityState={{ disabled: isDisabled, busy: loading }}
      disabled={isDisabled}
      style={resolvedStyle}
      className={cn(
        'relative min-h-[54px] w-full flex-row items-center justify-center overflow-hidden rounded-xl px-5 py-3.5 active:opacity-80',
        VARIANT_CLASSES[variant],
        isDisabled && 'opacity-50',
        className
      )}
      {...props}
    >
      {variant === 'primary' ? (
        <View pointerEvents="none" className="absolute inset-0">
          <Svg
            width="100%"
            height="100%"
            viewBox="0 0 100 100"
            preserveAspectRatio="none"
          >
            <Defs>
              <LinearGradient id={gradId} x1="0%" y1="0%" x2="100%" y2="100%">
                <Stop offset="0%" stopColor="#f97316" />
                <Stop offset="52%" stopColor="#ea580c" />
                <Stop offset="100%" stopColor="#c2410c" />
              </LinearGradient>
            </Defs>
            <Rect
              x={0}
              y={0}
              width={100}
              height={100}
              fill={`url(#${gradId})`}
            />
          </Svg>
        </View>
      ) : null}
      {loading ? (
        <ActivityIndicator size="small" color="#ffffff" className="mr-2.5" />
      ) : icon ? (
        <View className="mr-2.5">{icon}</View>
      ) : null}
      <RNText
        className={cn(
          'text-base tracking-wide',
          TEXT_CLASSES[variant],
          textClassName
        )}
      >
        {label}
      </RNText>
    </Pressable>
  );
}
