export type InvokeArgs =
  | Record<string, unknown>
  | unknown[]
  | string
  | number
  | boolean
  | null;

export interface Event<T = unknown> {
  event: string;
  payload: T;
}

export type EventCallback<T = unknown> = (event: Event<T>) => void;

export type UnlistenFn = () => void;

export type BinaryParams = Record<
  string,
  string | number | boolean | null | undefined
>;

export interface InvokeResponse<T = unknown> {
  id: string;
  ok: boolean;
  data?: T;
  error?: string;
}

export interface GouriInternals {
  binaryBase: string;
  invoke<T = unknown>(cmd: string, args?: unknown): Promise<T>;
  resolve<T = unknown>(resp: InvokeResponse<T>): void;
  listen<T = unknown>(
    event: string,
    handler: EventCallback<T>
  ): Promise<UnlistenFn>;
  emit<T = unknown>(event: string, payload?: T): Promise<void>;
  fetchBinary(name: string, params?: BinaryParams): Promise<ArrayBuffer>;
  invokeBinary(name: string, params?: BinaryParams): Promise<ArrayBuffer>;
}

export interface GouriGlobal {
  invoke<T = unknown>(cmd: string, args?: unknown): Promise<T>;
  listen<T = unknown>(
    event: string,
    handler: EventCallback<T>
  ): Promise<UnlistenFn>;
  emit<T = unknown>(event: string, payload?: T): Promise<void>;
  fetchBinary(name: string, params?: BinaryParams): Promise<ArrayBuffer>;
  invokeBinary(name: string, params?: BinaryParams): Promise<ArrayBuffer>;
}

declare global {
  interface Window {
    __GOURI_INTERNALS__?: GouriInternals;
    __GOURI__?: GouriGlobal;
  }
}

export function invoke<T = unknown>(cmd: string, args?: unknown): Promise<T>;

export function listen<T = unknown>(
  event: string,
  handler: EventCallback<T>
): Promise<UnlistenFn>;

export function emit<T = unknown>(event: string, payload?: T): Promise<void>;

export function fetchBinary(
  name: string,
  params?: BinaryParams
): Promise<ArrayBuffer>;

export function invokeBinary(
  name: string,
  params?: BinaryParams
): Promise<ArrayBuffer>;
