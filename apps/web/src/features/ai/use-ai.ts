import { type AIFeatureStatusKey, type AIStatus, ApiError, useGetAIStatus } from '@invoice-studio/api-client';
import { unwrap } from '@/lib/api';

// AI is optional (docs/PLAN.md §8). Entry points ask useAIFeature whether to
// show themselves: a feature is available only when the server has an AI
// provider configured and the owner switched the feature on in Settings → AI.
// Everything else in the app works the same with AI off.

/** The server's AI status, cached for a minute. */
export function useAIStatus() {
  const q = useGetAIStatus({ query: { staleTime: 60_000 } });
  return { status: q.data ? unwrap(q.data) : undefined, isLoading: q.isLoading };
}

export type FeatureState = { available: boolean; reason: string };

/** Whether an AI feature can be used, and if not, why (in words for people). */
export function featureState(status: AIStatus | undefined, key: AIFeatureStatusKey): FeatureState {
  if (!status) return { available: false, reason: 'Checking AI settings…' };
  if (!status.configured) {
    return {
      available: false,
      reason: "AI isn't set up on this server. The server's administrator can set AI_PROVIDER to turn it on.",
    };
  }
  const f = status.features.find((x) => x.key === key);
  if (!f?.enabled) {
    return { available: false, reason: `${f?.label ?? 'This feature'} is turned off. Turn it on in Settings → AI.` };
  }
  return { available: true, reason: '' };
}

export function useAIFeature(key: AIFeatureStatusKey): FeatureState {
  return featureState(useAIStatus().status, key);
}

/** A user-facing message for a failed AI request, including field problems. */
export function aiErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    const details = (err.problem?.errors ?? []).map((e) => e.message).filter(Boolean);
    if (err.message === 'validation failed' && details.length) return details.join(' ');
    if (err.status === 504) return `${err.message} The AI took too long; try again, or raise AI_TIMEOUT on the server.`;
    return err.message;
  }
  if (err instanceof Error) return err.message;
  return 'Something went wrong. Try again.';
}
