import { Platform } from 'react-native';
import {
  initBilling,
  logoutBilling,
  purchasePlan,
  PurchasesSDK,
  restorePurchases,
  setPurchasesLoaderForTesting,
} from '@/lib/billing';
import * as stencilApi from '@/lib/stencilApi';
import { PlanStatus } from '@/lib/types';

const { DEFAULT_DEMO_PLAN } = stencilApi;

describe('billing', () => {
  const originalOS = Platform.OS;
  const originalIOSKey = process.env.EXPO_PUBLIC_REVENUECAT_IOS_KEY;
  const originalAndroidKey = process.env.EXPO_PUBLIC_REVENUECAT_ANDROID_KEY;

  afterEach(() => {
    Object.defineProperty(Platform, 'OS', {
      value: originalOS,
      configurable: true,
    });
    process.env.EXPO_PUBLIC_REVENUECAT_IOS_KEY = originalIOSKey;
    process.env.EXPO_PUBLIC_REVENUECAT_ANDROID_KEY = originalAndroidKey;
    setPurchasesLoaderForTesting(undefined);
    jest.restoreAllMocks();
  });

  it('uses subscribePlan directly in mock billing mode', async () => {
    const plusPlan: PlanStatus = {
      ...DEFAULT_DEMO_PLAN,
      tier: 'plus',
      billingMode: 'mock',
    };
    const subSpy = jest
      .spyOn(stencilApi, 'subscribePlan')
      .mockResolvedValueOnce(plusPlan);

    const res = await purchasePlan('plus', 'mock', 'usr_1');
    expect(subSpy).toHaveBeenCalledWith('plus');
    expect(res).toEqual({ status: 'purchased', plan: plusPlan });
  });

  it('configures RevenueCat, purchases matching package, handles cancellation, and restores', async () => {
    Object.defineProperty(Platform, 'OS', { value: 'ios', configurable: true });
    process.env.EXPO_PUBLIC_REVENUECAT_IOS_KEY = 'appl_test_key';

    const sdk: PurchasesSDK = {
      configure: jest.fn(),
      logIn: jest.fn().mockResolvedValue(undefined),
      logOut: jest.fn().mockResolvedValue(undefined),
      getOfferings: jest.fn().mockResolvedValue({
        current: {
          identifier: 'default',
          availablePackages: [
            {
              identifier: '$rc_monthly_plus',
              product: { identifier: 'otzi_plus_monthly' },
            },
            {
              identifier: '$rc_monthly_pro',
              product: { identifier: 'otzi_pro_monthly' },
            },
          ],
        },
      }),
      purchasePackage: jest
        .fn()
        .mockRejectedValueOnce({ userCancelled: true })
        .mockResolvedValueOnce({
          customerInfo: { activeSubscriptions: ['otzi_pro_monthly'] },
        }),
      restorePurchases: jest
        .fn()
        .mockResolvedValue({ activeSubscriptions: ['otzi_pro_monthly'] }),
    };

    setPurchasesLoaderForTesting(async () => sdk);

    const proPlan: PlanStatus = {
      ...DEFAULT_DEMO_PLAN,
      tier: 'pro',
      billingMode: 'revenuecat',
      subscriptionStatus: 'active',
    };
    const syncSpy = jest
      .spyOn(stencilApi, 'syncBilling')
      .mockResolvedValue(proPlan);

    const ready = await initBilling('usr_1');
    expect(ready).toBe(true);
    expect(sdk.configure).toHaveBeenCalledWith({
      apiKey: 'appl_test_key',
      appUserID: 'usr_1',
    });

    const cancelled = await purchasePlan('pro', 'revenuecat', 'usr_1');
    expect(cancelled).toEqual({ status: 'cancelled' });
    expect(syncSpy).not.toHaveBeenCalled();

    const purchased = await purchasePlan('pro', 'revenuecat', 'usr_1');
    expect(sdk.purchasePackage).toHaveBeenLastCalledWith(
      expect.objectContaining({ identifier: '$rc_monthly_pro' })
    );
    expect(syncSpy).toHaveBeenCalledTimes(1);
    expect(purchased).toEqual({ status: 'purchased', plan: proPlan });

    const restored = await restorePurchases('usr_1');
    expect(sdk.restorePurchases).toHaveBeenCalledTimes(1);
    expect(syncSpy).toHaveBeenCalledTimes(2);
    expect(restored.tier).toBe('pro');

    await logoutBilling();
    expect(sdk.logOut).toHaveBeenCalledTimes(1);
  });
});
