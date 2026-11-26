import React from 'react';
import { Text as RNText, View } from 'react-native';
import { cn } from '@/lib/utils';

export interface BadgeProps {
  label: string;
  icon?: React.ReactNode;
  variant?: 'neutral' | 'accent' | 'success' | 'warning' | 'error';
  className?: string;
}

const BADGE_CLASSES: Record<NonNullable<BadgeProps['variant']>, string> = {
  neutral: 'border-zinc-800 bg-[#121218]',
  accent: 'border-orange-500/45 bg-orange-950/50',
  success: 'border-emerald-500/40 bg-emerald-950/50',
  warning: 'border-amber-500/45 bg-amber-950/50',
  error: 'border-red-500/45 bg-red-950/50',
};

const TEXT_CLASSES: Record<NonNullable<BadgeProps['variant']>, string> = {
  neutral: 'text-zinc-300',
  accent: 'text-orange-300',
  success: 'text-emerald-300',
  warning: 'text-amber-300',
  error: 'text-red-300',
};

export function Badge({
  label,
  icon,
  variant = 'neutral',
  className,
}: BadgeProps) {
  return (
    <View
      accessible
      accessibilityRole="text"
      accessibilityLabel={label}
      className={cn(
        'flex-row items-center self-start rounded-md border px-2.5 py-1.5',
        BADGE_CLASSES[variant],
        className
      )}
    >
      {icon ? <View className="mr-2">{icon}</View> : null}
      <RNText className={cn('font-sans-medium text-xs', TEXT_CLASSES[variant])}>
        {label}
      </RNText>
    </View>
  );
}
