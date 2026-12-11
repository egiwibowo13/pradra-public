/**
 * Shared transport. One place that knows the base path, the auth header, and
 * how Pradra reports an error — so the client and the worker cannot drift.
 */

/** The API mounts every resource under this prefix (docs/22-api-design.md). */
export const API_PREFIX = "/api/v1";

export const SDK_VERSION = "0.1.0";

/** The API's uniform error envelope (docs/22-api-design.md). */
export interface ApiErrorBody {
  code?: string;
  message?: string;
  request_id?: string;
  details?: Array<{ field?: string; issue?: string }>;
}

/** Thrown when the API returns a non-2xx response. */
export class ApiError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly requestId?: string;
  readonly details: Array<{ field?: string; issue?: string }>;

  constructor(status: number, body: ApiErrorBody) {
    const text = body.message || body.code || `HTTP ${status}`;
    super(body.request_id ? `${text} (request_id=${body.request_id})` : text);
    this.name = "ApiError";
    this.status = status;
    this.code = body.code;
    this.requestId = body.request_id;
    this.details = body.details ?? [];
  }
}

export interface HttpOptions {
  baseUrl: string;
  token?: string;
  fetch?: typeof fetch;
}

export class HttpClient {
  readonly baseUrl: string;
  token?: string;
  private readonly doFetch: typeof fetch;

  constructor(opts: HttpOptions) {
    this.baseUrl = opts.baseUrl.replace(/\/+$/, "");
    this.token = opts.token;
    const f = opts.fetch ?? globalThis.fetch;
    if (!f) {
      throw new Error(
        "No fetch available; pass { fetch } or run on Node >=18 / a browser",
      );
    }
    this.doFetch = f;
  }

  /**
   * Perform one request. A 204 resolves to `null` — the claim endpoint uses it
   * for "the queue is empty", so an empty body is a normal answer here, not a
   * parse failure.
   */
  async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = {
      Accept: "application/json",
      "User-Agent": `pradra-ts/${SDK_VERSION}`,
    };
    // FormData carries its own multipart boundary in the Content-Type the
    // runtime generates. Setting the header by hand here would omit the
    // boundary and the server would reject a body it can no longer parse.
    const isForm =
      typeof FormData !== "undefined" && body instanceof FormData;
    if (body !== undefined && !isForm) headers["Content-Type"] = "application/json";
    if (this.token) headers["Authorization"] = `Bearer ${this.token}`;

    const resp = await this.doFetch(`${this.baseUrl}${API_PREFIX}${path}`, {
      method,
      headers,
      body:
        body === undefined
          ? undefined
          : isForm
            ? (body as FormData)
            : JSON.stringify(body),
    });

    const text = await resp.text();
    if (!resp.ok) {
      let envelope: ApiErrorBody = {};
      try {
        envelope = (JSON.parse(text)?.error as ApiErrorBody) ?? {};
      } catch {
        /* non-JSON error body (e.g. a proxy 502) */
      }
      throw new ApiError(resp.status, envelope);
    }
    if (!text) return null as T;
    return JSON.parse(text) as T;
  }

  /**
   * Send a request and return the raw Response without reading the body — the
   * SSE transport (P-205) needs the body left open, which is exactly what
   * `request` must never do.
   */
  async raw(
    method: string,
    path: string,
    body?: unknown,
    accept = "text/event-stream",
    signal?: AbortSignal,
  ): Promise<Response> {
    const headers: Record<string, string> = {
      Accept: accept,
      "User-Agent": `pradra-ts/${SDK_VERSION}`,
    };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    if (this.token) headers["Authorization"] = `Bearer ${this.token}`;
    return this.doFetch(`${this.baseUrl}${API_PREFIX}${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    });
  }
}
