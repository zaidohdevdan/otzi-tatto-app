import React from 'react';
import { View, ViewProps } from 'react-native';
import { cn } from '@/lib/utils';

export interface CardProps extends ViewProps {
  className?: string;
}

export function Card({ className, children, ...props }: CardProps) {
  return (
    <View
      className={cn(
        'rounded-xl border border-zinc-800/90 border-t-zinc-700/45 bg-[#101015]/95 p-4',
        className
      )}
      {...props}
    >
      {children}
    </View>
  );
}
