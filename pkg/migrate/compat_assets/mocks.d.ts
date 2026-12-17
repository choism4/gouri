import type { InvokeArgs, InvokeOptions } from './core.js';

export type MockIPCOptions = {
  shouldMockEvents?: boolean;
};

export type MockIPCHandler = (
  cmd: string,
  payload?: InvokeArgs,
  options?: InvokeOptions
) => unknown;

export declare function mockIPC(
  cb: MockIPCHandler,
  options?: MockIPCOptions
): void;

export declare function mockWindows(
  current: string,
  ...additionalWindows: string[]
): void;

export declare function mockConvertFileSrc(
  osName: 'linux' | 'macos' | 'windows' | string
): void;

export declare function clearMocks(): void;
