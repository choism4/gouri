import { Resource } from './core.js';

export interface ImageSize {
  width: number;
  height: number;
}

export type JsImage = string | Uint8Array | ArrayBuffer | number[] | Image;

export declare class Image extends Resource {
  constructor(rid: number);
  static new(
    rgba: number[] | Uint8Array | ArrayBuffer,
    width: number,
    height: number
  ): Promise<Image>;
  static fromBytes(bytes: number[] | Uint8Array | ArrayBuffer): Promise<Image>;
  static fromPath(path: string): Promise<Image>;
  rgba(): Promise<Uint8Array>;
  size(): Promise<ImageSize>;
}

export function transformImage<T>(image: JsImage | null): T;
