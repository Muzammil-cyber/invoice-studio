/** Matches the server's minimum (auth.MinPasswordLength). */
export const MIN_PASSWORD = 10;

/**
 * Checks done before leaving the setup wizard's account step, so mistakes show
 * straight away. The server checks everything again.
 */
export function checkAccount(v: { name: string; email: string; password: string }): Record<string, string> {
  const errs: Record<string, string> = {};
  if (!v.name.trim()) errs.name = 'Enter your name.';
  if (!v.email.trim()) errs.email = 'Enter your email address.';
  else if (!/^[^\s@]+@[^\s@]+$/.test(v.email.trim())) errs.email = 'Enter an email address like name@example.com.';
  if ([...v.password].length < MIN_PASSWORD) errs.password = `Use at least ${MIN_PASSWORD} characters.`;
  return errs;
}

/** Checks for the change-password form. */
export function checkNewPassword(v: { newPassword: string; confirm: string }): Record<string, string> {
  const errs: Record<string, string> = {};
  if ([...v.newPassword].length < MIN_PASSWORD) errs.newPassword = `Use at least ${MIN_PASSWORD} characters.`;
  else if (v.confirm !== v.newPassword) errs.confirm = "This doesn't match the new password.";
  return errs;
}
