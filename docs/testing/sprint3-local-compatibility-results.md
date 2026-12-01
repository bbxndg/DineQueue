# Sprint 3 localhost UI and Node compatibility fixes

Date: 1 December 2026 ICT. Branch `fix/sprint3-localhost-ui-compatibility`, based on `sprint3-staging` at `219733af0164c2716ce846b4a742b9a8dbbf9884`. Verification applies to the uncommitted working tree. These fixes address exploratory findings in F-19 floor setup, the floor view and F-12 display settings; they preserve API permissions, schema and lifecycle rules.

## Changes

- Frontend label validation counts Unicode code points after trimming, matching Go `utf8.RuneCountInString`. Native HTML `maxLength` is removed from zone/code inputs because it counts UTF-16 units and truncated valid supplementary characters. Values exceeding 100/20 code points still produce validation errors and disable Save; backend validation remains authoritative.
- Floor and display settings use constrained grid tracks, shrinking selects/inputs and wrapping long text. Valid zone names and display addresses remain readable without hiding page overflow. Map/list selection and desktop layouts remain available.
- The web test command explicitly enables Node's built-in TypeScript stripping. Plain root `npm test` works on the declared minimum Node 22.17.0 without setting `NODE_OPTIONS` manually. No dependency or lockfile change is needed.

## Regression evidence

`apps/web/e2e/local-compatibility.spec.ts` adds four cases using generated users, an isolated restaurant/queue/configuration grant per case, and a disposable PostgreSQL database. Cleanup removes foreign-key references before deleting the generated user.

| Case | Before fixes | Fixed build |
|---|---|---|
| Type/save/reload 100 supplementary zone characters and 20 supplementary table characters | Native maxLength truncated the zone to 50 characters | PASS; exact values round-trip, and 101/21-character values are rejected |
| Edit the position of an API-created Unicode table | Valid 11-character table code / 51-character zone was rejected by UTF-16 length checks | PASS; position saves and labels remain unchanged |
| Floor with 100-character zone / 20-character code, map and list at 360px and 1280px | Page width 1749px at a 360px viewport | PASS; no horizontal page overflow at either width |
| Display settings with a valid 64-character slug at both widths | Page width 519px at a 360px viewport | PASS; saved address wraps and survives reload |

The four new browser cases ran against the preserved pre-fix production bundle and failed **4/4**, then passed **4/4** after rebuilding. The Unicode unit regression also failed against the original preview and passed after the fix. Neither RED result is an inferred or fabricated test-first commit.

## Checks

- Plain `npm test` on host Node **22.17.0**, with `NODE_OPTIONS` unset: **46/46 PASS**, no failures/skips.
- Equivalent web test command on cached production Node **22.23.4**: **46/46 PASS**, no failures/skips.
- `npm run lint`, `npm run typecheck`, `API_INTERNAL_URL=http://127.0.0.1:18087 npm run build`: PASS.
- New browser regression file against the production-built web application: **4/4 PASS**.
- Browser coverage: all **66 distinct cases passed across the completed full attempt and a clean-database rerun**. The full attempt recorded **59 PASS / 7 FAIL** after reusing the database from an interrupted run. All six affected spec files were rerun after recreating the disposable schema, migrating, seeding and provisioning: **14/14 PASS**, including all seven failures. This is not a claim of one uninterrupted 66/66 green run.

The first full attempt was interrupted after case 39 with exit 143 and no suite summary. Its reused fixtures then caused active-ticket and SQL-fixture failures in the completed attempt; a fresh isolated database resolved all seven without further application changes. Logs for both the failures and clean rerun are retained.

The runtime API is the unchanged staging backend. No backend source or migration was changed; the prior baseline audit's Go results are not presented as a new Go run for this frontend-only fix.

Browser environment: Chrome, production `next start` at `http://localhost:3107`, API bound to localhost:18087, disposable `dinequeue_ui_fix_test` database with synthetic users. `S3_RESTART_API_SCRIPT` targets only the task-created API container for existing restart cases. No developer database, Cloud SQL or public deployment was used.

Commands: `npm test`; `npm run lint`; `npm run typecheck`; `npm run build` with the isolated API origin; `npm --workspace apps/web run test:e2e -- local-compatibility.spec.ts`; and the full `npm --workspace apps/web run test:e2e` with the isolated environment variables. The cached Node image additionally ran `node --experimental-strip-types --test tests/*.test.mjs` against the same mounted source.

Logs are outside the repository under `/tmp/dq-ui-fix-*.log`: `unit-red`, `unit-green`, `node-image`, `lint`, `typecheck`, `build`, `browser-red`, `browser-green`, `browser-full` (interrupted), `browser-full-rerun` (59/7) and `browser-clean-rerun` (14/14). Screenshots in `/tmp/dq-ui-fix-evidence/` are localhost evidence, not public-URL captures. Fixed full-page screenshot widths are exactly 360px/1280px for the corresponding viewport checks.

No commit, push, deployment or teammate approval is claimed by this verification record.
