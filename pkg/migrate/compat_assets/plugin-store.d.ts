import type { UnlistenFn } from './event.js';

export type StoreOptions = {
  defaults?: { [key: string]: unknown };
  autoSave?: boolean | number;
  serializeFnName?: string;
  deserializeFnName?: string;
  createNew?: boolean;
  overrideDefaults?: boolean;
};

export type ReloadOptions = {
  ignoreDefaults?: boolean;
};

interface IStore {
  set(key: string, value: unknown): Promise<void>;
  get<T>(key: string): Promise<T | undefined>;
  has(key: string): Promise<boolean>;
  delete(key: string): Promise<boolean>;
  clear(): Promise<void>;
  reset(): Promise<void>;
  keys(): Promise<string[]>;
  values<T>(): Promise<T[]>;
  entries<T>(): Promise<Array<[key: string, value: T]>>;
  length(): Promise<number>;
  reload(options?: ReloadOptions): Promise<void>;
  save(): Promise<void>;
  onKeyChange<T>(key: string, cb: (value: T | undefined) => void): Promise<UnlistenFn>;
  onChange<T>(cb: (key: string, value: T | undefined) => void): Promise<UnlistenFn>;
  close(): Promise<void>;
}

export function load(path: string, options?: StoreOptions): Promise<Store>;
export function getStore(path: string): Promise<Store | null>;

export declare class LazyStore implements IStore {
  constructor(path: string, options?: StoreOptions);
  init(): Promise<void>;
  set(key: string, value: unknown): Promise<void>;
  get<T>(key: string): Promise<T | undefined>;
  has(key: string): Promise<boolean>;
  delete(key: string): Promise<boolean>;
  clear(): Promise<void>;
  reset(): Promise<void>;
  keys(): Promise<string[]>;
  values<T>(): Promise<T[]>;
  entries<T>(): Promise<Array<[key: string, value: T]>>;
  length(): Promise<number>;
  reload(options?: ReloadOptions): Promise<void>;
  save(): Promise<void>;
  onKeyChange<T>(key: string, cb: (value: T | undefined) => void): Promise<UnlistenFn>;
  onChange<T>(cb: (key: string, value: T | undefined) => void): Promise<UnlistenFn>;
  close(): Promise<void>;
}

export declare class Store implements IStore {
  private constructor(rid: number);
  get rid(): number;
  static load(path: string, options?: StoreOptions): Promise<Store>;
  static get(path: string): Promise<Store | null>;
  set(key: string, value: unknown): Promise<void>;
  get<T>(key: string): Promise<T | undefined>;
  has(key: string): Promise<boolean>;
  delete(key: string): Promise<boolean>;
  clear(): Promise<void>;
  reset(): Promise<void>;
  keys(): Promise<string[]>;
  values<T>(): Promise<T[]>;
  entries<T>(): Promise<Array<[key: string, value: T]>>;
  length(): Promise<number>;
  reload(options?: ReloadOptions): Promise<void>;
  save(): Promise<void>;
  onKeyChange<T>(key: string, cb: (value: T | undefined) => void): Promise<UnlistenFn>;
  onChange<T>(cb: (key: string, value: T | undefined) => void): Promise<UnlistenFn>;
  close(): Promise<void>;
}
