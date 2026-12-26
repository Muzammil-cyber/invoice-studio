import { createFileRoute } from '@tanstack/react-router';
import { ProfileEditor } from '@/features/business/profile-editor';

export const Route = createFileRoute('/settings/business_/new')({ component: NewProfile });

function NewProfile() {
  return <ProfileEditor />;
}
