import React from 'react';
import {
  ActivityIndicator,
  Pressable,
  PressableProps,
  Text as RNText,
  View,
} from 'react-native';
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
  primary: 'bg-orange-600 border border-orange-500',
  outline: 'bg-transparent border border-zinc-700',
  secondary: 'bg-zinc-900 border border-zinc-800',
  ghost: 'bg-transparent border border-transparent',
};

const TEXT_CLASSES: Record<ButtonVariant, string> = {
  primary: 'text-white font-sans-bold',
  outline: 'text-white font-sans-semibold',
  secondary: 'text-white font-sans-semibold',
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
  ...props
}: ButtonProps) {
  const isDisabled = disabled || loading;

  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel ?? label}
      accessibilityState={{ disabled: isDisabled, busy: loading }}
      disabled={isDisabled}
      className={cn(
        'min-h-[52px] w-full flex-row items-center justify-center rounded-lg px-5 py-3.5 active:opacity-80',
        VARIANT_CLASSES[variant],
        isDisabled && 'opacity-50',
        className
      )}
      {...props}
    >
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
