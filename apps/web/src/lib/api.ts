import { ApiError } from '@invoice-studio/api-client';

/** Returns the body of a successful generated response. Non-2xx responses already throw. */
export function unwrap<T extends { status: number; data: unknown }>(res: T): Extract<T, { status: 200 | 201 }>['data'] {
  return res.data as Extract<T, { status: 200 | 201 }>['data'];
}

/** A short, user-facing description of a failed request. */
export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof Error) return err.message;
  return 'Something went wrong';
}
