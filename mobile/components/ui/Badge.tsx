import React from 'react';
import { Text as RNText, View } from 'react-native';
import { cn } from '@/lib/utils';

export interface BadgeProps {
  label: string;
  icon?: React.ReactNode;
  variant?: 'neutral' | 'accent' | 'success' | 'error';
  className?: string;
}

const BADGE_CLASSES: Record<NonNullable<BadgeProps['variant']>, string> = {
  neutral: 'border-zinc-800 bg-zinc-900',
  accent: 'border-orange-600/40 bg-orange-600/15',
  success: 'border-emerald-600/40 bg-emerald-600/15',
  error: 'border-red-600/40 bg-red-600/15',
};

const TEXT_CLASSES: Record<NonNullable<BadgeProps['variant']>, string> = {
  neutral: 'text-zinc-300',
  accent: 'text-orange-400',
  success: 'text-emerald-400',
  error: 'text-red-400',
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
        'flex-row items-center self-start rounded-lg border px-3 py-1.5',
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
