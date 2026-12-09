/** Payload sent to a {@link ProgressHandler} while a transfer is in progress. */
export interface ProgressPayload {
  /** Bytes transferred since the previous progress event. */
  progress: number;
  /** Cumulative bytes transferred so far. */
  progressTotal: number;
  /** Total size in bytes (0 when a download has no Content-Length). */
  total: number;
  /** Approximate transfer speed in bytes per second. */
  transferSpeed: number;
}

export type ProgressHandler = (progress: ProgressPayload) => void;

/** HTTP method used to send the file in {@link upload}. */
export declare enum HttpMethod {
  Post = 'POST',
  Put = 'PUT',
  Patch = 'PATCH',
}

export declare function upload(
  url: string,
  filePath: string,
  progressHandler?: ProgressHandler,
  headers?: Record<string, string> | Map<string, string>,
  method?: HttpMethod,
): Promise<string>;

export declare function download(
  url: string,
  filePath: string,
  progressHandler?: ProgressHandler,
  headers?: Record<string, string> | Map<string, string>,
  body?: string,
): Promise<void>;
