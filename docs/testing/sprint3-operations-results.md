# Sprint 3 Feat 4 — Host operations history and analytics

Verification date: 30 November 2026 ICT. Branch `feat4/sprint3-host-history-analytics`, based on `sprint3-staging` at `92e01ed3e861ed1a9c307d5133426b2a668f9c39`. Verification ran against the working tree before it was split into focused commits, not a released SHA. Scope: F-11 staff/F-18, FR-018/032, BR-014, S3-AC-07 and R01–R07 under the versioned #55 contracts.

## Implemented behavior

Host navigation exposes `/host/history` and `/host/analytics`. Both use existing session authentication and current queue grants. Filters use restaurant-local inclusive dates, a maximum of 31 calendar dates, and an optional restaurant zone. History is paginated by recorded instant plus stable event key. Legacy terminal tickets with no events use their original join time and an explicit legacy label; no completion timestamp is invented. Event aggregation does not multiply rows through table membership. Responses exclude customer/actor identity, email, free-text metadata and credentials.

Reports count service-date ticket outcomes separately from event-time seating/checkout milestones. Durations include units, sample counts and invalid/incomplete exclusions; absent means and zero-denominator rates are null. Occupancy sums clipped occupied seconds per table member. Inventory snapshots are forward-effective, so earlier periods return `HISTORICAL_CONFIGURATION_UNAVAILABLE`; multiple registered queues return `SHARED_FLOOR_DENOMINATOR_UNDEFINED` for utilization. Queue-scoped occupied time remains available.

Migration 0008 adds snapshots and reporting indexes without editing migrations 0001–0007. Existing guarded floor provisioning captures inventory in the same transaction under the floor lock. Reports use a read-only REPEATABLE READ transaction and never trigger hold expiry or lifecycle mutations. The later floor editor must call the snapshot helper for every accepted edit and preserve historical table labels before permitting renames.

## Executed cases

| STS | Actual verification |
|---|---|
| R01 | `TestS3OperationsReadGuards` and `TestS3OperationsScopeAndValidation`: anonymous/Customer denial, granted queue, unknown/ungranted scope, missing zone, duplicate/unknown keys, invalid dates, inclusive 31/32 days, grant revocation and private no-store reads |
| R02 | `TestS3OperationsReconciliationAndCoverage`: waits 120/240 plus uncalled cancellation reconcile to mean 180 / samples 2 / excluded 1. `TestS3OperationsPersistedHistoryAndReport` checks a persisted two-member group counts once |
| R03 | The same persisted test checks separate completed/cancelled/no-show ticket outcomes, seated/closed groups and exact 240-second cleaning. Pure reconciliation excludes missing/negative durations and returns null for empty means/rates |
| R04 | `TestS3OperationDatesAndCursor`: restaurant-local bounds and New York DST 23/25-hour dates. Reconciliation explicitly clips a spanning two-table assignment to report generation time and excludes HELD-only groups |
| R05 | Persisted fixtures reconcile occupied 1200 / denominator 2400 / utilization 50%, missing historical coverage and shared-floor null reasons. Pure tests split the denominator at an in-service inventory change |
| R06 | Persisted history tests use five tied-time lifecycle events with two members, three legacy outcomes, two-item keyset pages, changed cursor filters, zone exclusion and a no-PII assertion. Lifecycle data remains unchanged by reads |
| R07 | `operations-report.spec.ts`: actual manual completion, history/report rendering, empty period, stale result on transport/malformed response, recovery, revoked grant, paging, filter reset, zone exclusion and queue switching |

`TestFloorMigrationPreservesLegacyRows` verifies an upgrade from populated legacy data, unchanged users/tickets/counters, preserved MANUAL mode, migration rerun and a non-backdated initial snapshot. `TestS3OperationsConfigurationSnapshotRollback` verifies a snapshot rolls back with its caller transaction.

## Results and commands

The host has no Go toolchain, so Go commands ran inside the cached Go 1.26.10 checker image with a read-only source mount and disposable PostgreSQL 18.6. Full Go tests use `dinequeue_feat4_test`, separate from migrated/seeded `dinequeue_feat4_browser_test`. Browser checks use Chrome, a production-built Next.js application at `http://localhost:3013` and an API with local development-origin settings. No public deployment was touched.

```sh
# apps/api, with TEST_DATABASE_URL set only to the isolated database:
go vet -tags=integration ./...
go test -tags=integration -race -count=1 -v ./...
go test -run 'TestS3OperationsReconciliationAndCoverage|TestS3OperationDatesAndCursor' -count=1 -v ./internal/queue

# repository root, using the available Node 24 runtime:
npm --workspace apps/web test
npm --workspace apps/web run lint
npm --workspace apps/web run typecheck
npm --workspace apps/web run build
npm --workspace apps/web run test:e2e -- readiness.spec.ts
npm --workspace apps/web run test:e2e -- --grep-invert '^L7 readiness: skip unavailable party'
npm --workspace apps/web run test:e2e -- operations-report.spec.ts queue-operations.spec.ts sprint1-review.spec.ts ticket-states.spec.ts
```

Full Go vet/integration/race passed: **129 top-level tests and 83 subtests**, no failures or skips. Final additional pure date/clipping/configuration-transition assertions passed. Web unit checks passed **37 tests**, no failures/skips; lint, TypeScript and production build passed.

All **54 distinct browser cases passed across the recorded batches**, including real API restart H12, Sprint 1/Lab 7/Sprint 2/Customer history regression and the new reporting workflows. This is not a claim that one uninterrupted full-suite invocation passed: the broad batch had 46 passes and seven fixture failures; the affected files plus final reporting cases were rerun sequentially and passed **11/11** after correcting the local test harness. The separately executed readiness case passed **1/1**. No final case remains skipped or failing.

The readiness workflow runs first on clean seeded accounts; the remaining suite runs separately because the older My Ticket case deliberately leaves a seed account's active ticket. Generated-account reporting cases clean up their own queues/users. `S3_RESTART_API_SCRIPT` points only to the task-created API container, so H12 can perform a real restart against the same persisted database.

## Baseline and intermediate failures

A retained baseline reproduction against unchanged `92e01ed` requests the new history route with an authenticated granted Host. It fails with HTTP **404 instead of 200**. The current read-guard test passes. This reproduction is retrospective evidence of the missing endpoint; no committed RED-before-GREEN sequence is claimed.

An early test fixture used the wrong cookie name and returned 401; that attempt is excluded from behavioral RED. The first implementation run found GORM named parameters adjacent to `=` were not bound; corrected SQL spacing made the guarded reads pass. Full regression initially found a migration test hardcoded to seven versions; it now expects eight and asserts forward-only snapshots. An initial browser assertion matched both the application's alert and Next.js's route announcer; scoping the assertion to the operations panel resolved the selector ambiguity. These corrected targets passed. A later reporting test used an exact wrapped-label text selector for a select; it now locates the combobox by its accessible name, and zone/queue switching passed. Six legacy browser fixtures initially failed because the local Docker `psql` wrapper did not forward PG environment variables; forwarding them resolved the setup errors. One existing Join workflow encountered a generated queue from an overlapping reporting run and collided with its directly inserted sequence fixture. The affected files were rerun sequentially after the overlapping run ended; all 11 cases passed. Neither issue required a production lifecycle change. Both failing and corrected logs are retained.

Logs remain outside the repository under `/tmp/dq-s3-feat4-*.log`: `red`, `go-final`, `corrected`, `target-final`, `webunit`, `lint`, `typecheck`, `build`, `readiness`, `browser-final`, `browser-target` and `browser-retest`. Screenshots captured by the final reporting workflow are local evidence under `/tmp/dq-s3-feat4-evidence/`; they are not public-URL captures.

## Issue and remaining release gates

The GitHub integration could search the repository but Issue creation returned HTTP 403, `Resource not accessible by integration`. No new Issue number was assigned. Suggested title: `[Sprint 3 - Feat 4] Host operations history and analytics`; link #55, AC07, R01–R07, this result record and the feature branch. The Issue is being tracked during implementation; do not claim it preceded code.

Local implementation and checks do not establish teammate approval, staging integration or deployed acceptance. Remaining work is teammate review of formulas/exclusions and snapshot integration, staging/main release checks and a deployed smoke. Numerical ETA, public display, floor editing and restaurant-wide aggregation remain separate features. No TA approval gate is introduced here.

## Review amendments — 30 November 2026

These changes are based on pushed commit `ed8ef8405bb1efdb637eec2a7c462aa2dc0c2f4b` and were verified in the working tree before the requested commit split. They address the three review suggestions without changing the report cohorts or lifecycle writes.

1. The response reader checks that no-show fractions and non-null utilization reconcile with their operands, using relative tolerance `1e-9`. The new unit test failed on the original parser with a missing expected exception, then passed after validation was added. Browser interception supplies individually valid but inconsistent rate/utilization fields; both cases preserve the last successful result with the error notice.
2. A persistent `role=status`, `aria-live=polite`, atomic region announces initial and additional record counts and end of history. The 45-record browser fixture checks 20 → 40 → 45 records, announcements on both additional pages and preserved keyboard focus. The exhausted control uses guarded `aria-disabled` rather than being removed from the DOM.
3. Production reporting now uses an embedded parameterized SQL aggregate and returns one fixed-size JSON row. PostgreSQL calculates counts, means/samples/exclusions, clipped per-member occupancy, inventory spans and coverage totals. The service retains authorization and its read-only REPEATABLE READ transaction. The previous Go formulas/row reader exist only in test files as an independent parity oracle. No migration change is required.

Existing persisted fixtures compare SQL with the oracle for missing coverage, complete coverage, zone filtering and shared-floor cases, including durations, rates, occupancy, denominator and utilization. Additional tests cover active occupancy clipped by generation time, HELD-only groups and empty periods. A 6,000-ticket fixture verifies 4,000 completed/2,000 cancelled, wait mean 180, samples 4,000 and exclusions 2,000. Its aggregate is **one row / 831 bytes**; actual `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)` also reports one root row. One local run measured 95.553 ms; this is a fixture observation, not a production latency or speedup claim. The initial EXPLAIN decoder expected an integer but PostgreSQL returned `1.00`; using a numeric decoder fixed that test-only failure.

Final `go vet -tags=integration ./...` and full integration/race regression passed: **131 top-level tests and 83 subtests**, zero failures/skips.

The web unit suite passes **38 tests**, with no failures/skips. Lint, TypeScript and the production build pass. Production-built browser checks pass **4/4**: the revised reporting workflows plus Customer History H08/H09 regression. This review does not claim that the earlier 54-case browser suite was rerun in full.

Commands include `go vet -tags=integration ./...`, `go test -tags=integration -race -count=1 -v ./...`, `npm --workspace apps/web test`, lint/typecheck/build, and `npm --workspace apps/web run test:e2e -- operations-report.spec.ts history.spec.ts --grep 'S3 operations|H08|H09'`. Both databases are disposable and separate (`dinequeue_review_test` and `dinequeue_review_browser_test`). Logs are outside the repository at `/tmp/dq-s3-review-{web-red,web-green,go-target,volume,go-final,lint,typecheck,build,browser}.log`. The verification phase performed no commit, push or deployed check.
