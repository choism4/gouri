import { Resource, invoke } from './core.js';

/**
 * `@tauri-apps/api/image` `Image`: RGBA pixels kept in the calling webview's
 * resource table on the backend (`plugin:image|*`).
 */
export class Image extends Resource {
  /**
   * Creates an Image from a resource ID. For internal use only.
   *
   * @param {number} rid
   */
  constructor(rid) {
    super(rid);
  }

  /**
   * Creates a new Image using RGBA data, in row-major order from top to
   * bottom, and with specified width and height.
   *
   * @param {number[] | Uint8Array | ArrayBuffer} rgba
   * @param {number} width
   * @param {number} height
   * @returns {Promise<Image>}
   */
  static async new(rgba, width, height) {
    return invoke('plugin:image|new', {
      rgba,
      width,
      height,
    }).then((rid) => new Image(rid));
  }

  /**
   * Creates a new image using the provided bytes by inferring the file
   * format. PNG and ICO are decoded, as in Tauri; other formats are refused.
   *
   * @param {number[] | Uint8Array | ArrayBuffer} bytes
   * @returns {Promise<Image>}
   */
  static async fromBytes(bytes) {
    return invoke('plugin:image|from_bytes', {
      bytes,
    }).then((rid) => new Image(rid));
  }

  /**
   * Creates a new image using the provided path, decoded like
   * {@link Image.fromBytes}.
   *
   * @param {string} path
   * @returns {Promise<Image>}
   */
  static async fromPath(path) {
    return invoke('plugin:image|from_path', { path }).then((rid) => new Image(rid));
  }

  /**
   * Returns the RGBA data for this image, in row-major order from top to
   * bottom.
   *
   * @returns {Promise<Uint8Array>}
   */
  async rgba() {
    return invoke('plugin:image|rgba', {
      rid: this.rid,
    }).then((buffer) => new Uint8Array(buffer));
  }

  /**
   * Returns the size of this image.
   *
   * @returns {Promise<{ width: number, height: number }>}
   */
  async size() {
    return invoke('plugin:image|size', { rid: this.rid });
  }
}

/**
 * Transforms image from various types into a type acceptable by Rust (the
 * `JsImage` argument of menu, tray and clipboard commands).
 *
 * @template T
 * @param {string | Uint8Array | ArrayBuffer | number[] | Image | null | undefined} image
 * @returns {T}
 */
export function transformImage(image) {
  const ret =
    image == null
      ? null
      : typeof image === 'string'
        ? image
        : image instanceof Image
          ? image.rid
          : image;

  return ret;
}
