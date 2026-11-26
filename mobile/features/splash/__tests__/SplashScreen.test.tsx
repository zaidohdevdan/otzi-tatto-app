import React from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react-native';
import { SplashScreen } from '@/features/splash/SplashScreen';

describe('SplashScreen', () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  it('renders brand emblem, wordmark and atelier subtitle', async () => {
    await render(<SplashScreen onFinish={jest.fn()} />);

    expect(screen.getByText('ÖTZI TATTOO')).toBeTruthy();
    expect(screen.getByText('ATELIÊ DE DECALQUE & REFINO')).toBeTruthy();
    expect(screen.getByLabelText('Emblema Ötzi Tattoo')).toBeTruthy();
  });

  it('allows tapping to skip immediately and fires onFinish only once', async () => {
    const onFinish = jest.fn();
    await render(<SplashScreen onFinish={onFinish} durationMs={1800} />);

    await fireEvent.press(screen.getByTestId('splash-screen'));
    expect(onFinish).toHaveBeenCalledTimes(1);

    await act(async () => {
      jest.advanceTimersByTime(3000);
    });
    expect(onFinish).toHaveBeenCalledTimes(1);
  });

  it('auto-finishes cleanly after durationMs elapses', async () => {
    const onFinish = jest.fn();
    await render(<SplashScreen onFinish={onFinish} durationMs={1400} />);

    expect(onFinish).not.toHaveBeenCalled();

    await act(async () => {
      jest.advanceTimersByTime(2000);
    });
    expect(onFinish).toHaveBeenCalledTimes(1);
  });
});
