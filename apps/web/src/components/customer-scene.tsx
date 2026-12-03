import { useId } from 'react';

/** Decorative, deterministic SVG: no requests, timers or queue-state simulation. */
export function CustomerScene() {
  const texture = useId();
  return <aside className="customer-scene hidden lg:block" aria-label="DineQueue dining illustration">
    <div className="customer-scene-heading"><span className="customer-scene-dot" />THE DINEQUEUE EXPERIENCE</div>
    <svg viewBox="0 0 420 370" fill="none" className="w-full" aria-hidden="true">
      <defs>
        <pattern id={texture} width="28" height="28" patternUnits="userSpaceOnUse"><circle cx="1" cy="1" r="1" fill="#6c1728" opacity=".12" /></pattern>
      </defs>
      <rect x="12" y="14" width="396" height="342" rx="180" fill={`url(#${texture})`} />
      <path d="M65 278V150a145 145 0 0 1 290 0v128" fill="#f3e7df" />
      <path d="M87 268V152a123 123 0 0 1 246 0v116" stroke="#ddc5b8" />
      <path d="M45 308h330" stroke="#d8c3b7" strokeWidth="2" />
      <ellipse cx="211" cy="296" rx="128" ry="17" fill="#6c1728" opacity=".08" />
      {/* Chairs, a generous shared table and two place settings. */}
      <rect x="70" y="159" width="54" height="94" rx="25" fill="#6c1728" />
      <rect x="80" y="172" width="34" height="65" rx="16" stroke="#ac6a75" />
      <rect x="296" y="159" width="54" height="94" rx="25" fill="#6c1728" />
      <rect x="306" y="172" width="34" height="65" rx="16" stroke="#ac6a75" />
      <g className="customer-scene-table">
        <rect x="108" y="139" width="204" height="146" rx="58" fill="#d6b9a0" />
        <rect x="108" y="131" width="204" height="146" rx="58" fill="#fbf6ed" stroke="#c4a58c" strokeWidth="2" />
        <path d="M211 134v140" stroke="#e5d4c2" strokeDasharray="3 6" />
        <circle cx="157" cy="207" r="34" fill="white" stroke="#e2d2c4" strokeWidth="2" />
        <circle cx="157" cy="207" r="25" stroke="#b88372" />
        <circle cx="263" cy="207" r="34" fill="white" stroke="#e2d2c4" strokeWidth="2" />
        <circle cx="263" cy="207" r="25" stroke="#b88372" />
        <path d="M155 190c-18 7-16 27 3 29 18-3 19-24 1-29" fill="#6c1728" opacity=".85" />
        <path d="M146 200l21 10M150 212l14-17" stroke="#f3d7ae" strokeWidth="3" strokeLinecap="round" />
        <path d="M250 204c5-16 23-13 26 1-2 17-24 20-26-1" fill="#6d8263" />
        <circle cx="260" cy="202" r="5" fill="#d7ad6a" /><circle cx="269" cy="212" r="4" fill="#d7ad6a" />
        <path d="M120 191v30m-4-30v10h8v-10m166 0v30m-4-30v10h8v-10" stroke="#9d8274" strokeWidth="2" strokeLinecap="round" />
        <circle cx="210" cy="164" r="12" fill="#ead4be" stroke="#ba9679" />
        <path d="M209 166v-22m0 8c-14 0-15-12-15-12 12-1 15 12 15 12m0-5c11-1 13-11 13-11-11-2-13 11-13 11" stroke="#6d8263" strokeWidth="3" strokeLinecap="round" />
      </g>
      {/* A ticket motif, intentionally without a fabricated live ticket number. */}
      <g className="customer-scene-ticket">
        <rect x="258" y="63" width="107" height="72" rx="10" fill="#6c1728" transform="rotate(8 258 63)" />
        <path d="m280 84 59 8m-62 9 36 5" stroke="#f7e7d3" strokeWidth="3" strokeLinecap="round" />
        <circle cx="341" cy="114" r="10" fill="#f7e7d3" /><path d="m337 114 3 3 5-6" stroke="#6c1728" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
        <path d="m269 119 80 11" stroke="#b67a86" strokeDasharray="3 4" />
      </g>
      <g stroke="#a67b69" strokeWidth="2" strokeLinecap="round" className="customer-scene-steam">
        <path d="M149 161c-8-11 8-14 0-25" /><path d="M161 156c-8-11 8-14 0-25" />
      </g>
      <path d="M65 103v16m-8-8h16m279 153v12m-6-6h12" stroke="#b18b6a" strokeWidth="2" strokeLinecap="round" />
    </svg>
    <p className="customer-scene-kicker">GOOD FOOD. GOOD COMPANY.</p>
    <h2 className="customer-scene-title">Make room<br />for good times.</h2>
    <p className="customer-scene-caption">From your place in line<br />to a place at the table.</p>
    <div className="customer-scene-footer"><span>DineQueue</span><span>WALK-IN DINING</span></div>
  </aside>;
}
