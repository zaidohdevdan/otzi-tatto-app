import React from 'react';
import { Text as RNText, TextProps as RNTextProps } from 'react-native';
import { cn } from '@/lib/utils';

export type TextVariant = 'display' | 'title' | 'body' | 'muted' | 'caption';

export interface TextProps extends RNTextProps {
  variant?: TextVariant;
  className?: string;
}

const VARIANT_CLASSES: Record<TextVariant, string> = {
  display: 'font-display text-4xl uppercase tracking-[2px] text-[#faf7f2]',
  title: 'font-sans-bold text-xl tracking-tight text-[#faf7f2]',
  body: 'font-sans text-base text-zinc-100',
  muted: 'font-sans text-sm text-zinc-400',
  caption: 'font-sans-medium text-xs text-zinc-400',
};

export function Text({ variant = 'body', className, ...props }: TextProps) {
  return (
    <RNText className={cn(VARIANT_CLASSES[variant], className)} {...props} />
  );
}
