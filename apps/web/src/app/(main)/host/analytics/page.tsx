import { HostOperationsPage } from '@/components/host-operations-page';

export default function Page({ searchParams }: { searchParams: Promise<{ queueId?: string | string[] }> }) {
  return <HostOperationsPage view="analytics" searchParams={searchParams} />;
}
