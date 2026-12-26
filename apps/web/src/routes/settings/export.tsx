import { createFileRoute } from '@tanstack/react-router';
import { ExportPage } from '@/features/export/export-page';

export const Route = createFileRoute('/settings/export')({ component: ExportPage });
