/** What the route guard needs to know about the session. */
export type AuthState = { setupRequired: boolean; signedIn: boolean };

export type AuthRedirect = { to: '/setup' | '/login' | '/'; search?: { redirect?: string } };

/** Pages shown full-screen, without the app's sidebar. */
export const authPages = ['/login', '/setup'] as const;

export function isAuthPage(pathname: string): boolean {
  return (authPages as readonly string[]).includes(pathname);
}

/**
 * Where to send someone before rendering `pathname`, or null to let them in.
 * `href` is the full path with its query string, kept so sign-in can return there.
 */
export function authRedirect(state: AuthState, pathname: string, href: string): AuthRedirect | null {
  if (state.setupRequired) return pathname === '/setup' ? null : { to: '/setup' };
  if (pathname === '/setup') return { to: state.signedIn ? '/' : '/login' };
  if (state.signedIn) return pathname === '/login' ? { to: '/' } : null;
  if (pathname === '/login') return null;
  return { to: '/login', search: href === '/' ? {} : { redirect: href } };
}

/**
 * The in-app path to go to after signing in. Only same-site paths are allowed,
 * so a crafted link can't send someone to another site.
 */
export function safeRedirect(target: unknown): string {
  if (typeof target !== 'string' || !target.startsWith('/') || target.startsWith('//') || target.startsWith('/\\')) {
    return '/';
  }
  if (isAuthPage(target.split(/[?#]/)[0] ?? '')) return '/';
  return target;
}
