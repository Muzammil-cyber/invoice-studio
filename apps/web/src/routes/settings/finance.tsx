import { createFileRoute } from '@tanstack/react-router';
import { FinanceSettings } from '@/features/finance/finance-settings';

export const Route = createFileRoute('/settings/finance')({ component: FinanceSettings });
