import { invoke } from './core.js';

/**
 * `@tauri-apps/plugin-http` for Gouri: `fetch()` runs in the Go backend,
 * limited to the URLs the capability's http scope allows.
 */

const ERROR_REQUEST_CANCELLED = 'Request cancelled';

const bodyFinalizer =
  typeof FinalizationRegistry !== 'undefined' && typeof WeakRef !== 'undefined'
    ? new FinalizationRegistry((dropBody) => {
        void dropBody();
      })
    : undefined;

async function readRequestBody(request) {
  const signal = request.signal;
  if (signal.aborted) {
    throw new Error(ERROR_REQUEST_CANCELLED);
  }
  if (request.body === null) {
    return new ArrayBuffer(0);
  }
  const reader = request.body.getReader();
  const abort = () => {
    void reader.cancel().catch(() => {});
  };
  signal.addEventListener('abort', abort, { once: true });
  try {
    const body = new ReadableStream({
      async pull(controller) {
        const { done, value } = await reader.read();
        if (done) controller.close();
        else controller.enqueue(value);
      },
    });
    return await new Response(body).arrayBuffer();
  } catch (error) {
    abort();
    throw error;
  } finally {
    signal.removeEventListener('abort', abort);
    reader.releaseLock();
  }
}

function patchResponse(response, url, headers) {
  Object.defineProperty(response, 'url', { value: url, writable: false });
  Object.defineProperty(response, 'headers', { value: new Headers(headers), writable: false });
  Object.defineProperty(response, 'clone', {
    value: function () {
      return patchResponse(Response.prototype.clone.call(this), url, headers);
    },
  });
  return response;
}

/**
 * Fetch a resource from the network. Same signature as the browser fetch,
 * plus the client options `maxRedirections`, `connectTimeout`, `proxy` and
 * `danger`.
 *
 * @param {URL | Request | string} input
 * @param {RequestInit & import('./plugin-http.js').ClientOptions} [init]
 * @returns {Promise<Response>}
 */
export async function fetch(input, init) {
  const maxRedirections = init?.maxRedirections;
  const connectTimeout = init?.connectTimeout;
  const proxy = init?.proxy;
  const danger = init?.danger;

  if (init) {
    delete init.maxRedirections;
    delete init.connectTimeout;
    delete init.proxy;
    delete init.danger;
  }

  const headers = init?.headers
    ? init.headers instanceof Headers
      ? init.headers
      : new Headers(init.headers)
    : new Headers();

  const req = new Request(input, init);
  const signal = req.signal;
  const buffer = await readRequestBody(req);

  for (const [key, value] of req.headers) {
    if (!headers.get(key)) {
      headers.set(key, value);
    }
  }

  const headersArray =
    headers instanceof Headers
      ? Array.from(headers.entries())
      : Array.isArray(headers)
        ? headers
        : Object.entries(headers);

  const mappedHeaders = headersArray.map(([name, val]) => [
    name,
    typeof val === 'string' ? val : val.toString(),
  ]);

  if (signal.aborted) {
    throw new Error(ERROR_REQUEST_CANCELLED);
  }

  const clientConfig = {
    method: req.method,
    url: req.url,
    headers: mappedHeaders,
    maxRedirections,
    connectTimeout,
    proxy,
    danger,
  };

  const rid = await invoke('plugin:http|fetch', new Uint8Array(buffer), {
    headers: {
      'client-config': encodeURIComponent(JSON.stringify(clientConfig)),
    },
  });

  let requestCancelled = false;
  const abortRequest = () => {
    if (requestCancelled) return;
    requestCancelled = true;
    void invoke('plugin:http|fetch_cancel', { rid }).catch(() => {});
  };

  if (signal.aborted) {
    abortRequest();
    throw new Error(ERROR_REQUEST_CANCELLED);
  }

  let response;
  try {
    signal.addEventListener('abort', abortRequest, { once: true });
    response = await invoke('plugin:http|fetch_send', { rid });
  } catch (error) {
    if (signal.aborted) {
      throw Object.assign(new Error(ERROR_REQUEST_CANCELLED), { cause: error });
    }
    throw error;
  } finally {
    signal.removeEventListener('abort', abortRequest);
  }

  if (signal.aborted) {
    abortRequest();
    throw new Error(ERROR_REQUEST_CANCELLED);
  }

  const { status, statusText, url, headers: responseHeaders, rid: responseRid } = response;

  let bodyController;
  const finalizerToken = {};
  let bodyClosed = false;
  const finishBody = () => {
    bodyClosed = true;
    bodyFinalizer?.unregister(finalizerToken);
    signal.removeEventListener('abort', abortBody);
    bodyController = undefined;
  };
  const dropBody = () => {
    if (bodyClosed) return Promise.resolve();
    finishBody();
    return invoke('plugin:http|fetch_cancel_body', { rid: responseRid }).catch(() => {});
  };
  const abortBody = () => {
    bodyController?.deref()?.error(ERROR_REQUEST_CANCELLED);
    void dropBody();
  };

  const readChunk = async (controller) => {
    try {
      const data = await invoke('plugin:http|fetch_read_body', { rid: responseRid });
      if (bodyClosed) return;
      const dataUint8 = new Uint8Array(data);
      const lastByte = dataUint8[dataUint8.byteLength - 1];
      const actualData = dataUint8.slice(0, dataUint8.byteLength - 1);
      if (lastByte === 1) {
        finishBody();
        controller.close();
        return;
      }
      controller.enqueue(actualData);
    } catch (error) {
      if (bodyClosed) return;
      controller.error(error);
      void dropBody();
    }
  };

  const source = {
    start: (controller) => {
      bodyController = bodyFinalizer ? new WeakRef(controller) : { deref: () => controller };
      signal.addEventListener('abort', abortBody, { once: true });
    },
    pull: (controller) => readChunk(controller),
    cancel: () => dropBody(),
  };

  try {
    const body =
      req.method === 'HEAD' || [101, 103, 204, 205, 304].includes(status)
        ? null
        : new ReadableStream(source);
    if (body !== null) {
      bodyFinalizer?.register(source, dropBody, finalizerToken);
    }
    return patchResponse(new Response(body, { status, statusText }), url, responseHeaders);
  } catch (error) {
    void dropBody();
    throw error;
  }
}
