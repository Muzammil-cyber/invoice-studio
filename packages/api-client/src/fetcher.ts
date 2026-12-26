/** RFC 9457 problem details, as returned by the API on errors. */
export interface Problem {
  title?: string;
  status?: number;
  detail?: string;
  errors?: { message?: string; location?: string; value?: unknown }[];
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly problem: Problem | undefined,
  ) {
    super(problem?.detail ?? problem?.title ?? `Request failed with status ${status}`);
    this.name = 'ApiError';
  }
}

/**
 * Fetch wrapper used by every generated request. Same-origin only: the web app
 * is served by the API, and Vite proxies /api in development.
 * Throws ApiError for non-2xx responses so TanStack Query treats them as errors.
 */
export const apiFetch = async <T>(url: string, init: RequestInit = {}): Promise<T> => {
  const res = await fetch(url, { credentials: 'same-origin', ...init });
  const type = res.headers.get('content-type') ?? '';
  let data: unknown;
  if (res.status !== 204) {
    data = type.includes('json') ? await res.json() : await res.blob();
  }
  if (!res.ok) {
    throw new ApiError(res.status, type.includes('json') ? (data as Problem) : undefined);
  }
  return { data, status: res.status, headers: res.headers } as T;
};
