// The shape the console's request() rejects with on a non-2xx: an Error that
// also carries the HTTP `status` and, when the response body parsed as JSON,
// that parsed body. Tests throw this so a page walks the same path production
// does; the code under test reads it through `asApiError()` in src/api.ts,
// which is the same shape.
export interface HttpErrorInit {
  status?: number
  body?: unknown
}

export function httpError(
  message: string,
  init: HttpErrorInit = {},
): Error & { status?: number; body?: unknown } {
  return Object.assign(new Error(message), init)
}
