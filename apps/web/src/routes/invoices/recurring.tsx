import { createFileRoute } from '@tanstack/react-router';
import { SchedulesPage } from '@/features/recurring/schedules-page';

export const Route = createFileRoute('/invoices/recurring')({ component: SchedulesPage });
