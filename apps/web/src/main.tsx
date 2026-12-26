import { ApiError } from '@invoice-studio/api-client';
import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createRouter, RouterProvider } from '@tanstack/react-router';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { authRedirect } from './features/auth/guard';
import { isSessionExpired, setSignedOut } from './features/auth/session';
import { routeTree } from './routeTree.gen';
import './styles.css';

// Any request that fails with 401 means the session expired or was ended
// elsewhere: send the user to sign in, then back to where they were.
function onRequestError(err: unknown) {
  const { pathname, href } = router.state.location;
  if (!isSessionExpired(err, pathname)) return;
  setSignedOut(queryClient);
  const target = authRedirect({ setupRequired: false, signedIn: false }, pathname, href);
  if (target) void router.navigate(target);
}

const queryClient = new QueryClient({
  queryCache: new QueryCache({ onError: onRequestError }),
  mutationCache: new MutationCache({ onError: onRequestError }),
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      // Retrying a 4xx (signed out, not found, invalid) gives the same answer.
      retry: (count, err) => count < 1 && !(err instanceof ApiError && err.status < 500),
      refetchOnWindowFocus: false,
    },
  },
});

const router = createRouter({ routeTree, defaultPreload: 'intent', context: { queryClient } });

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router;
  }
}

createRoot(document.getElementById('root') as HTMLElement).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
