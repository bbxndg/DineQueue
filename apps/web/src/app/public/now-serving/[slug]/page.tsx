import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { NowServingBoard } from '@/components/now-serving-board';
import { displaySlugPattern } from '@/lib/now-serving';

// Public page: no session read, no cookies, no private data in the rendered source.
// Current calls are fetched client-side from the public API only.
export const metadata: Metadata = { title: 'Now serving · DineQueue', referrer: 'no-referrer', robots: { index: false, follow: false } };

export default async function NowServingPage({ params }: { params: Promise<{ slug: string }> }) {
  const { slug } = await params;
  if (!displaySlugPattern.test(slug)) notFound();
  return <main className="mx-auto min-h-screen max-w-4xl px-6 py-10">
    <p className="text-xl font-semibold text-wine">DineQueue</p>
    <NowServingBoard slug={slug} />
  </main>;
}
