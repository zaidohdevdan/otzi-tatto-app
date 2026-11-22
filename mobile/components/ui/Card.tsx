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
        'rounded-lg border border-zinc-800 bg-zinc-900 p-4',
        className
      )}
      {...props}
    >
      {children}
    </View>
  );
}
