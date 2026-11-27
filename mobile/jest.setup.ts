(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true;

jest.mock('react-native-safe-area-context', () => {
  const mockReact = require('react');
  const { View } = require('react-native');
  return {
    SafeAreaProvider: ({ children }: { children: unknown }) =>
      mockReact.createElement(View, null, children),
    SafeAreaView: ({ children, ...props }: { children: unknown }) =>
      mockReact.createElement(View, props, children),
    useSafeAreaInsets: () => ({ top: 0, right: 0, bottom: 0, left: 0 }),
  };
});

jest.mock('@react-native-community/slider', () => {
  const mockReact = require('react');
  const { View } = require('react-native');
  return function MockSlider(props: Record<string, unknown>) {
    return mockReact.createElement(View, {
      testID: 'threshold-slider',
      ...props,
    });
  };
});

jest.mock('react-native-svg', () => {
  const mockReact = require('react');
  const { View } = require('react-native');
  const createSvgMock = (name: string) =>
    function MockSvgElement({
      children,
      ...props
    }: {
      children?: unknown;
      [key: string]: unknown;
    }) {
      return mockReact.createElement(
        View,
        { testID: `svg-${name.toLowerCase()}`, ...props },
        children
      );
    };
  const Svg = createSvgMock('Svg');
  return {
    __esModule: true,
    default: Svg,
    Svg,
    Defs: createSvgMock('Defs'),
    LinearGradient: createSvgMock('LinearGradient'),
    RadialGradient: createSvgMock('RadialGradient'),
    Stop: createSvgMock('Stop'),
    G: createSvgMock('G'),
    Path: createSvgMock('Path'),
    Circle: createSvgMock('Circle'),
    Line: createSvgMock('Line'),
    Rect: createSvgMock('Rect'),
    Polygon: createSvgMock('Polygon'),
  };
});

jest.mock('lucide-react-native', () => {
  const mockReact = require('react');
  const { View } = require('react-native');
  return new Proxy(
    {},
    {
      get: (_target, prop) => {
        if (prop === '__esModule') return true;
        return function MockIcon(props: Record<string, unknown>) {
          return mockReact.createElement(View, {
            testID: `icon-${String(prop)}`,
            ...props,
          });
        };
      },
    }
  );
});

const mockSecureStoreMap = new Map<string, string>();
jest.mock('expo-secure-store', () => ({
  getItemAsync: jest.fn(async (key: string) =>
    mockSecureStoreMap.has(key) ? (mockSecureStoreMap.get(key) ?? null) : null
  ),
  setItemAsync: jest.fn(async (key: string, value: string) => {
    mockSecureStoreMap.set(key, value);
  }),
  deleteItemAsync: jest.fn(async (key: string) => {
    mockSecureStoreMap.delete(key);
  }),
  isAvailableAsync: jest.fn(async () => true),
}));

jest.mock('react-native-purchases', () => ({
  __esModule: true,
  default: {
    configure: jest.fn(),
    logIn: jest.fn().mockResolvedValue({}),
    logOut: jest.fn().mockResolvedValue({}),
    getOfferings: jest.fn().mockResolvedValue({ current: null }),
    purchasePackage: jest.fn(),
    restorePurchases: jest.fn().mockResolvedValue({}),
  },
}));
