import Link from 'next/link';
import type { ComponentProps } from 'react';

/** Quiet navigation styling, distinct from the filled operational action. */
export function HostNavigationLink({ children, className, ...props }: ComponentProps<typeof Link>) {
  const href = String(props.href);
  const home = href.split('?')[0] === '/host/queue' && children === 'Queue board';
  const path = home ? 'M3 10 12 3l9 7M5 9v12h5v-7h4v7h5V9' : href.includes('/history') ? 'M3 12a9 9 0 1 0 3-6M3 3v6h6M12 7v5l3 2'
    : href.includes('/analytics') ? 'M4 4v16h16M8 16v-4m4 4V8m4 8V5'
    : href.includes('/floor/setup') ? 'M4 7h16M4 17h16M8 4v6m8 4v6'
    : href.includes('/floor') ? 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z'
    : href.includes('/display') ? 'M3 4h18v13H3zM8 21h8m-4-4v4'
    : 'M8 6h12M8 12h12M8 18h12M3 6h1m-1 6h1m-1 6h1';
  return <Link {...props} className={`host-nav-link ${home ? 'host-nav-link--home' : ''} ${className?.replace(/\baction-button\b/g, '') ?? ''}`}>
    <span className="host-nav-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round"><path d={path} /></svg></span>
    <span>{children}</span>
  </Link>;
}
