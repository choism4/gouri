export declare const SERIALIZE_TO_IPC_FN = "__TAURI_TO_IPC_KEY__";

export type InvokeArgs = Record<string, unknown>;

export interface InvokeOptions {
  headers?: HeadersInit | Record<string, string>;
}

export interface GouriInternals {
  invoke<T = unknown>(cmd: string, args?: InvokeArgs): Promise<T>;
  emit?(event: string, payload?: unknown): Promise<void> | void;
  emitTo?(target: string | Record<string, unknown>, event: string, payload?: unknown): Promise<void> | void;
  appVersion?: string;
  appName?: string;
  windowLabel?: string;
}

export function invoke<T = unknown>(
  cmd: string,
  args?: InvokeArgs,
  options?: InvokeOptions
): Promise<T>;

export function transformCallback<T = unknown>(
  callback?: (response: T) => void,
  once?: boolean
): number;

export declare class Channel<T = unknown> {
  readonly id: number;
  onmessage: (response: T) => void;
  constructor(onmessage?: (response: T) => void);
  toJSON(): string;
}

export declare class Resource {
  get rid(): number;
  constructor(rid: number);
  close(): Promise<void>;
}

export function convertFileSrc(filePath: string, protocol?: string): string;

export function isTauri(): boolean;
