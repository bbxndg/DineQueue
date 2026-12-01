# Sprint 3 Feat 7 — Quality, integration and release verification (F-13)

Scope: F-13 / NFR-001–009 and the relevant NFR-010/013/015 boundaries / S3-AC-10 / STS G01–G04. Branch `feat7/sprint3-quality-release` from `sprint3-staging` at **`d960f3f90dd3c24692cd1a9389042b23aa9202d9`** (Feats 1–6: PRs #67, #68, #70, #71, #72, #78). Executed 1 December 2026, Asia/Bangkok.

Tested identities: the Go, web and first browser runs used the **clean** `d960f3f` worktree. The final browser run and G02/G03 used `d960f3f` plus this branch's uncommitted changes, which touch only `apps/web/e2e/` and documentation (no application code). Nothing here is a deployed or CI result.

## Environment

Windows 11 laptop, AMD Ryzen 7 7435HS (8 cores / 16 threads), 15.7 GB RAM (about 5.5 GB free at the start). Docker Desktop VM: 16 CPUs, 7.6 GB. PostgreSQL 18.6 in the disposable container `dq-l7poll-db`. Go runs in `golang:1.26.10-bookworm` (`-race` needs cgo) against isolated `dq_go_test` (one schema per fixture). Browser: disposable `dq_f5_test` (migrate, seed, `provision-floor`), API as a native Windows build on 127.0.0.1:18087, production `next start` at `http://127.0.0.1:3107`, Node 22.23.4, installed Chrome, one worker. Logs and the load tool live in this session's scratch directory on the same machine, outside the repository. No public deployment, Cloud SQL or shared developer database was touched; all accounts are synthetic.

## G01 — Automated regression

| Time (ICT) | Command | Result |
|---|---|---|
| 13:15 | `go test -race ./...`, `go vet ./...`, `go vet -tags=integration ./...`, `go test -tags=integration -race -count=1 -v ./...` (clean `d960f3f`) | PASS: **153 top-level / 83 subtests, 0 fail, 0 skip**; vet OK |
| 13:20 | `npm test`, `npm run lint`, `npm run typecheck`, `npm run build` (clean `d960f3f`, build with the test `API_INTERNAL_URL`) | PASS: 45 unit tests, 0 fail/skip |
| 13:22–13:30 | Full `npm run test:e2e` after DB reset, API restart and 60 s login-limiter wait (clean `d960f3f`) | **60/60 PASS** (7.9 min) |
| 13:42–13:51 | Same, with D1 fix and the new G03 spec | **62/62 PASS** (8.2 min) in one uninterrupted run |
| 13:51 | `npm test`, lint, typecheck on the final worktree | PASS (45 unit) |
| 14:08 | Same Go command on the final worktree (adds `cmd/loadgen` and its 3 unit tests; no application code changed) | PASS: **156 top-level / 83 subtests, 0 fail, 0 skip**; vet OK |
| 13:58 | `python3 -m unittest discover -s deploy/tests -p 'test_smoke.py'` (the CI command) | 10/10 PASS |

Coverage of the regression (by suite): S1 sign-in/session/RBAC, join 1–16 and daily numbering, ownership 404s, MANUAL call/complete and concurrency (Go `TestF0*`, browser auth/join/my-ticket/queue-operations/sprint1-review); Lab 7 readiness, FIFO and polling lifecycle (`TestL7*`, readiness, polling, polling-lifecycle); S2 matching, hold/expiry, seat, cancel/no-show, checkout/cleaning, activation (`TestSeating*`, `TestF08*`, `TestF09*`, `TestF16*`, floor/matching/seating/cancel-no-show/turnover specs); S3 history H01–H12, queues/status Q/U, reporting R01–R07, floor setup F01–F08, public display P01–P03.

**Required CI is not yet green for this candidate:** `CI Docker` runs only on PRs into `main`/`gcp-staging`, so no Sprint 3 feature commit has CI evidence. It runs on the release PR (see the release procedure).

## G02 — Local read load

Tool: `apps/api/cmd/loadgen` (in the repository since this branch; not built into any image, and it refuses non-loopback base URLs). `prepare` writes SQL that inserts 12 synthetic Customers with sessions and 8 sessions for the seeded Host, then runs **20 closed-loop authenticated readers with zero think time**: Customers alternate own active / own history; Hosts cycle granted floor / operations report / operations history for the last 30 days. Warm-up 30 s (excluded), measured **5 minutes**, directly against a native API on 127.0.0.1:18088 (the Next.js proxy is not in the path) backed by the separate disposable `dq_s3load_test`. Database at test time: **74 MB**, 53,600 tickets (3,600 recent terminal tickets for the 12 Customers + 50,000 historical seated tickets), 50,000 assignments, 98,243 member rows, 200 tables, 154 edges. Dropped afterwards.

Two measured runs on the same data set and machine: **run A** (13:34–13:40) used the first scratch version of the tool. **Run B** (14:02–14:08) used the in-repository `cmd/loadgen`, which is identical apart from the added loopback guard, and was rerun so the cited tool is reviewable. Run A:

| Route | Requests | Errors | p50 ms | p95 ms | p99 ms | max ms |
|---|---:|---:|---:|---:|---:|---:|
| Customer `GET /me/queue-entries/active` | 197,734 | 0 | 7.6 | 16.4 | 22.1 | 65.1 |
| Customer `GET /me/queue-entries/history` | 197,734 | 0 | 8.7 | 17.6 | 23.4 | 59.8 |
| Host `GET /host/queues/{q}/floor` | 24,290 | 0 | 33.8 | 45.3 | 53.9 | 86.6 |
| Host `GET /host/queues/{q}/history` | 24,291 | 0 | 26.3 | 37.2 | 45.2 | 92.6 |
| Host `GET /host/queues/{q}/operations-report` | 24,290 | 0 | 35.0 | 46.8 | 61.0 | 137.8 |
| **All routes** | **468,339** | **0** | 9.0 | **35.2** | 43.2 | 137.8 |

Run A: throughput 1,561 req/s, error rate 0 %.

Run B (`apps/api/cmd/loadgen`):

| Route | Requests | Errors | p50 ms | p95 ms | p99 ms | max ms |
|---|---:|---:|---:|---:|---:|---:|
| Customer active | 170,414 | 0 | 8.6 | 19.5 | 27.2 | 82.4 |
| Customer history | 170,416 | 0 | 9.9 | 20.9 | 28.8 | 105.8 |
| Host floor | 21,184 | 0 | 38.7 | 55.4 | 70.7 | 136.1 |
| Host operations history | 21,186 | 0 | 30.1 | 45.5 | 58.3 | 127.2 |
| Host operations report | 21,185 | 0 | 39.9 | 56.3 | 71.3 | 123.8 |
| **All routes** | **404,385** | **0** | 10.4 | **40.8** | 52.1 | 136.1 |

Run B: throughput 1,348 req/s, error rate 0 %. In both runs every route's p95 is below 1 s locally (the slowest is 56.3 ms in run B); the difference between runs is single-machine variance.

Reproduce (disposable `_test` database only): `go run ./cmd/loadgen prepare -customers 12 -hosts 8 -history 300 -tokens <tmp>/tokens.json -sql <tmp>/setup.sql`, apply `setup.sql` with `psql`, start the API on a loopback port, then `go run ./cmd/loadgen run -base http://127.0.0.1:<port> -tokens <tmp>/tokens.json -warmup 30s -duration 5m`. Delete the token and SQL files afterwards. The token files from these runs were deleted. Limits: one machine, API and database co-located, no network latency, no Next.js hop, and synthetic data. This is **not** a Cloud Run/Cloud SQL measurement, so the target is met locally only.

## G03 — Keyboard, labels, focus and layout (360 px and 1280 px)

New `e2e/accessibility.spec.ts` checks 12 pages at each width: Customer home, join, My Ticket, Ticket history, ticket detail; Host queue board, floor, operations history, analytics, floor setup, public display settings; the public now-serving page. Each page is checked for horizontal overflow and an accessible name on every link, button and form control. A keyboard Tab walk must reach every enabled visible control and show a visible focus indicator on each one, kept in view. Status must appear as text ("CALLED", "Completed", the called code).

Result in the final run: **24/24 page checks, 0 issues**. Tab stops per page (both widths): home 5, join 5, My Ticket 5, history 4, detail 4, queue board 6, floor 13, operations history 11, analytics 11, floor setup 54, display settings 8, public page 0 (it has no controls).

The first two attempts failed for **test-tool reasons, not product defects**, and are kept for transparency. Chromium's native `<input type="date">` has internal day/month/year Tab stops, and two date inputs produced the same element key. The walk now treats consecutive stops on one element as one control and identifies elements by a per-node marker.

Empty, error and conflict states are covered by the existing feature specs and are not repeated here: history empty/initial/later-page failure (H09), floor/report stale snapshot and denial, floor setup stale save with reapply/discard, display settings stale 409 and invalid address, seating hold expiry and conflicts. Manual screen-reader testing was **not** performed.

## Defects

| ID | Defect | Reproduction | Fix and retest |
|---|---|---|---|
| D1 | Lab 7 `polling-lifecycle.spec.ts` cases L7-T-16 (two cases) and L7-T-17 timed out intermittently at the default 30 s Playwright budget | Three Feat 6 full runs failed once each (30.0 s timeout; one at `context.newPage()` while the host was short of resources). Here they took 23.2–24.6 s on clean `d960f3f` | Per-case `test.setTimeout(60_000)` with a reason, the same pattern the file already uses for L7-T-13/15. No retries and no assertion changed. Final run 62/62 (23.0–24.2 s) |
| — | Feat 6's UUID-shaped slug defect | Fixed and covered in PR #78 | Covered by P01/P02 again in G01 |
| D2 | The first version of the new smoke display check (found before commit) assumed JSON 404s, but a rollback web image has no rewrite for `/api/v1/public/...` and Next.js serves an HTML 404, so the workflow's rollback smoke would have failed | Real local requests through `next start`: the new API returns JSON `NOT_FOUND`, and an unknown path returns the HTML 404 page | `display_off` accepts either, as long as no `ticketCode`/`tickets` appear; unit tests cover both bodies and leak cases; the predicates were also run against the captured real bodies (all true) |

No product defect was found in this pass.

## Release-safety checks (item 7)

| Check | Evidence |
|---|---|
| Migration preservation | `TestFloorMigrationPreservesLegacyRows` (populated S1/Lab 7 data through 0012, rerun, MANUAL default, 12 versions); `TestFloorConfigurationMigrationPreservesSeatingHistory` (populated S2 assignments/members/events through 0009–0012, labels backfilled) — in G01 |
| Default-off public display | `TestF12PublicDisplayLifecycle` and browser P01: no row → 404 and `{enabled:false,slug:null,version:0}` |
| Configuration permissions | `TestF19ConfigurationPermissions`, `TestF12DisplaySettingsPermissionsAndValidation`, browser F19 case 4 and P01/P02 |
| Rollback on failure | `TestF19AuditFailureRollsBack`, `TestF12DisplaySettingsAudit` (audit failure → no change), seating/turnover/cancel/no-show rollback tests |
| Same-database app restart | Browser H12 (history), F19 case 1 (floor layout) and P01 restart case (display settings), each restarting the real API process |

## S3 acceptance reconciliation

| AC | Feature | Local evidence on integrated `d960f3f` | Remaining for acceptance |
|---|---|---|---|
| S3-AC-01–04 | F-11 customer history (#56) | H01–H12 in G01 | CI on release PR; deployed smoke |
| S3-AC-05 | F-10 additional queues | Q01–Q03 in G01 | Same |
| S3-AC-06 | F-17 status/position | U01–U03 in G01 | Same |
| S3-AC-07 | F-11 staff history + F-18 reporting | R01–R07 in G01 | Same, plus reviewed formulas (recorded in Feat 4 results) |
| S3-AC-08 | F-12 public display | P01–P03 in G01 | Same; public smoke with an authorized enabled display; trusted-proxy limiter decision (DEC-047) |
| S3-AC-09 | F-19 floor setup | F01–F08 in G01 | Same; operator grant on the deployed DB only with authorization |
| S3-AC-10 | F-13 quality/release | G01 local PASS (CI pending), G02 local PASS, G03 PASS | **G04 NOT RUN** |

No retained Sprint 3 requirement was dropped.

## Release tooling added (G04 preparation)

- `deploy/smoke_test.py` adds two read-only anonymous checks that run in every `Deploy demo`, including rollbacks: Host `/api/v1/host/queues` is 401 `UNAUTHENTICATED`, and the reserved slug `smoke-check-display-off` returns 404 without call data. `python3 -m unittest discover -s deploy/tests -p 'test_smoke.py'`: **10/10 PASS** (2 new), the same command CI runs.
- `apps/api/cmd/loadgen` (see G02): `go vet` and `go test -race ./cmd/loadgen` **3/3 PASS** (loopback-only guard, nearest-rank percentile, hashed session tokens). A real attempt against `https://dinequeue.example.test` was refused.

## G04 — Deployed release and public smoke: NOT RUN

The candidate has not been merged to `main` or deployed. The demo service still runs `main` @ `9131b0a` from [Deploy demo run 46042838656](https://github.com/bbxndg/DineQueue/actions/runs/46042838656) (27 Nov 2026), which predates Feats 3–6. G04 needs:
1. a reviewed release PR `sprint3-staging` → `main` with green `CI Docker`;
2. an authorized merge and the resulting `Deploy demo` run;
3. the public smoke checklist and same-database restart in [the release procedure](../release/sprint3-release-procedure.md) §4, with the exact SHA, revision, image digests and run URLs recorded here.

**S3-AC-10 and Sprint 3 release acceptance are therefore not established.**
