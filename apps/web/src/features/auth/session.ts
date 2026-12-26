import { ApiError, type AuthOwner, type AuthStatusOutputBody, getAuthStatus, logout } from '@invoice-studio/api-client';
import { type QueryClient, queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { unwrap } from '@/lib/api';
import { isAuthPage } from './guard';

/**
 * The session as the app sees it. The route guard reads this before every
 * navigation; sign-in, setup and sign-out write it directly so the guard sees
 * the change without another request.
 */
export const authStatusQuery = queryOptions({
  queryKey: ['auth', 'status'] as const,
  queryFn: async ({ signal }): Promise<AuthStatusOutputBody> => unwrap(await getAuthStatus({ signal })),
  staleTime: 5 * 60_000,
});

export function useAuthStatus() {
  return useQuery(authStatusQuery);
}

/** Records a successful sign-in (or setup) so the guard lets the user in. */
export function setSignedIn(queryClient: QueryClient, owner: AuthOwner) {
  queryClient.setQueryData(authStatusQuery.queryKey, { setupRequired: false, signedIn: true, owner });
}

/** Records that the session is gone and drops everything loaded while signed in. */
export function setSignedOut(queryClient: QueryClient) {
  queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== 'auth' });
  queryClient.setQueryData(authStatusQuery.queryKey, { setupRequired: false, signedIn: false });
}

export function useSignOut() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  return useMutation({
    mutationFn: () => logout(),
    onSettled: async (_data, err) => {
      // A 401 means the session had already ended: the user is signed out either way.
      if (err && !(err instanceof ApiError && err.status === 401)) return;
      setSignedOut(queryClient);
      await navigate({ to: '/login' });
    },
  });
}

/**
 * Whether a failed request means the session expired or was ended elsewhere, so
 * the user should be sent to sign in. A 401 on the sign-in or setup page is a
 * wrong password, not an expired session.
 */
export function isSessionExpired(err: unknown, pathname: string): boolean {
  return err instanceof ApiError && err.status === 401 && !isAuthPage(pathname);
}
