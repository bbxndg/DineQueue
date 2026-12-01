# Sprint 3 floor map fixes — local verification

Date: 1 December 2026 ICT. Branch: `fix/sprint3-localhost-ui-compatibility`, based on `327f902`. Verification covers uncommitted frontend changes; no release or production verification is claimed.

## Findings and changes

| Finding | Change |
|---|---|
| Adding two tables through setup saved both at (50,50); the upper card intercepted clicks on the lower one. | Suggest a position with the greatest distance from existing table centers in the selected zone, using a deterministic set of candidate coordinates. Existing positions and approved connections are unchanged. Dense layouts can still overlap. |
| Boundary cards were clamped inside the map while SVG lines kept raw percentages. | Measure the map and render line endpoints at the same clamped pixel centers as the cards, updating on resize. Interior card placement is preserved. |
| Existing/manual overlaps had no explanation or direct recovery action in Map view. | Detect actual card overlap, show an explanation and a Use List view action. Individual selection remains available without rewriting saved coordinates. |

## Evidence

Three new browser cases in `apps/web/e2e/local-compatibility.spec.ts` all failed against the preserved pre-fix production bundle, then passed after implementation. They check boundary line/card geometry after resize, adding/saving/selecting new tables through the web without editing positions, and selecting existing overlapping tables through the list fallback while preserving their saved coordinates. All three exercise 360px and 1280px viewports.

- Unit suite: **47/47 PASS** on Node 22.17.0, including zone-scoped position suggestions without mutation of saved rows.
- Lint, TypeScript check and production build: PASS.
- Browser checks: **20/20 PASS** on the final production build: accessibility, setup, floor, all seven compatibility/map regressions, matching, hold/seat and turnover.

Environment: Chrome, production `next start` at `http://localhost:3107`, unchanged backend from `327f902`, disposable `dinequeue_map_fix_test` PostgreSQL database. No public URL or developer database was modified. Backend tests were not rerun for these frontend changes. The earlier full 66/66 baseline browser result predates these changes and is not claimed as a new full-suite run.

Commands: `npm test`, `npm run lint`, `npm run typecheck`, `API_INTERNAL_URL=http://127.0.0.1:18087 npm run build`; browser checks use `npm --workspace apps/web run test:e2e -- accessibility.spec.ts floor-setup.spec.ts floor.spec.ts local-compatibility.spec.ts matching.spec.ts seating.spec.ts turnover.spec.ts` with isolated test environment variables and the task-local API restart script.

Logs: `/tmp/dq-map-fix-{red,green,regression,final-browser,unit,lint,types,build}.log`. Local screenshots: `/tmp/dq-map-fix-evidence/{boundary,new-tables,overlap}-{360,1280}.png`. These are localhost captures, not public deployment evidence. No commit or push was performed for these fixes.
