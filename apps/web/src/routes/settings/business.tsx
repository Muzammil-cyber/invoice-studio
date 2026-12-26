import { createFileRoute } from '@tanstack/react-router';
import { ProfileList } from '@/features/business/profile-list';

export const Route = createFileRoute('/settings/business')({ component: ProfileList });
