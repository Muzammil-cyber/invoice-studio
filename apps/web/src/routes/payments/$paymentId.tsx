import { createFileRoute } from '@tanstack/react-router';
import { PaymentDetail } from '@/features/payments/payment-detail';

export const Route = createFileRoute('/payments/$paymentId')({ component: Page });

function Page() {
  const { paymentId } = Route.useParams();
  return <PaymentDetail paymentId={paymentId} />;
}
