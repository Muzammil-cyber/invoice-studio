import { useGetBusinessProfile } from '@invoice-studio/api-client';
import { createFileRoute, Link } from '@tanstack/react-router';
import { LoaderCircle } from 'lucide-react';
import { ProfileEditor } from '@/features/business/profile-editor';
import { errorMessage, unwrap } from '@/lib/api';

export const Route = createFileRoute('/settings/business_/$id')({ component: EditProfile });

function EditProfile() {
  const { id } = Route.useParams();
  const q = useGetBusinessProfile(id, { query: { staleTime: 0 } });
  if (q.isPending) return <LoaderCircle className="size-5 animate-spin text-ink-muted" aria-label="Loading" />;
  if (q.isError) {
    return (
      <div className="grid gap-2">
        <p role="alert" className="text-[13px] text-danger">
          {errorMessage(q.error)}
        </p>
        <Link to="/settings/business" className="text-[13px] text-accent underline">
          Back to business profiles
        </Link>
      </div>
    );
  }
  // Keyed so switching between profiles starts a fresh form.
  const profile = unwrap(q.data);
  return <ProfileEditor key={profile.id} profile={profile} />;
}
