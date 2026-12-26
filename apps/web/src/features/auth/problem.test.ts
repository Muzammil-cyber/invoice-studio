import { ApiError } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { fieldErrors, formError } from './problem';

const invalid = new ApiError(422, {
  detail: 'Some details need fixing.',
  errors: [
    { location: 'body.email', message: 'Enter an email address like name@example.com.' },
    { location: 'body.email', message: 'second message is ignored' },
    { location: 'body.password', message: 'Use at least 10 characters.' },
    { location: 'query.x', message: 'not a body field' },
  ],
});

describe('fieldErrors', () => {
  it('maps body locations to field names', () => {
    expect(fieldErrors(invalid)).toEqual({
      email: 'Enter an email address like name@example.com.',
      password: 'Use at least 10 characters.',
    });
  });
  it('is empty for other errors', () => {
    expect(fieldErrors(new Error('x'))).toEqual({});
    expect(fieldErrors(null)).toEqual({});
  });
});

describe('formError', () => {
  it('stays quiet when every problem is shown next to a field', () => {
    expect(formError(invalid, ['email', 'password'])).toBeUndefined();
  });
  it('shows the detail when a problem has no field on this form', () => {
    expect(formError(invalid, ['email'])).toBe('Some details need fixing.');
    expect(formError(new ApiError(401, { detail: "That email and password don't match." }), [])).toBe(
      "That email and password don't match.",
    );
  });
  it('explains server and network failures', () => {
    expect(formError(new ApiError(500, { detail: 'boom' }), [])).toMatch(/server could not finish/);
    expect(formError(new TypeError('Failed to fetch'), [])).toMatch(/Could not reach the server/);
    expect(formError(null, [])).toBeUndefined();
  });
});
