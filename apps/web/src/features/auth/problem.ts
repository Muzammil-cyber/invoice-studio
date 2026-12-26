import { ApiError } from '@invoice-studio/api-client';

/**
 * Field errors from an API problem response, keyed by body field name
 * (`errors[].location` "body.email" becomes "email"). The first message per field wins.
 */
export function fieldErrors(err: unknown): Record<string, string> {
  const out: Record<string, string> = {};
  if (!(err instanceof ApiError)) return out;
  for (const e of err.problem?.errors ?? []) {
    const field = e.location?.startsWith('body.') ? e.location.slice('body.'.length) : undefined;
    if (field && e.message && !(field in out)) out[field] = e.message;
  }
  return out;
}

/** The message to show above a form: the problem's detail, unless field errors already say it all. */
export function formError(err: unknown, fields: readonly string[]): string | undefined {
  if (!err) return undefined;
  if (err instanceof ApiError) {
    const errs = fieldErrors(err);
    if (Object.keys(errs).length > 0 && Object.keys(errs).every((f) => fields.includes(f))) return undefined;
    if (err.status === 0 || err.status >= 500) return 'The server could not finish this. Try again in a moment.';
    return err.message;
  }
  return 'Could not reach the server. Check your connection and try again.';
}
