import { CustomerScene } from '@/components/customer-scene';
import type { ReactNode } from 'react';
import Link from 'next/link';
import { SignOut } from '@/components/sign-out';

export function MyTicketShell({ csrfToken, children }: { csrfToken: string; children: ReactNode }) {
  return <main className="mx-auto min-h-screen max-w-6xl px-6 py-10 sm:px-12">
    <header className="flex items-center justify-between gap-4 border-b border-wine/20 pb-6">
      <Link href="/" className="text-xl font-semibold tracking-tight text-wine">DineQueue</Link>
      <SignOut csrfToken={csrfToken} />
    </header>
    <div className="grid items-start gap-10 py-14 lg:grid-cols-[minmax(0,1.35fr)_minmax(0,0.9fr)]">
      <section className="min-w-0">{children}</section>
      <CustomerScene />
    </div>
  </main>;
}
