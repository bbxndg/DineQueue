# Sprint 3 Feat 5 — Host floor setup and seating activation

Verification date: 30 November 2026 ICT. Branch `feat5/sprint3-floor-setup`, created from `sprint3-staging` at `75c2cc394b44f3758df17e5c0beb8a83a55400f4` (Feat 4, including migration 0008 and SQL reporting, is integrated there). All results below apply to the **uncommitted working tree** over that SHA, not to a committed, reviewed or deployed SHA. Scope: F-19, FR-033-S3-v1, BR-015/016/025, S3-AC-09 and STS F01–F08. Feature numbering here is workflow numbering (Feat 5), not legacy F-05.

## Implemented behavior

- **Permission.** Migration `0009_floor_configuration.sql` adds `restaurant_configuration_grants` (restaurant/user, active flag, grant/update/revoke timestamps). It assigns nobody. The operator-only commands `db grant-floor-configuration` / `db revoke-floor-configuration` require the exact current database name and, with `APP_ENV=production`, `--i-understand-production`. They accept only an active HOST, are idempotent and log the before/after state. There is no HTTP grant route; a Host cannot grant itself or another Host. Ordinary queue grants never confer configuration rights.
- **API.** `GET /api/v1/host/restaurants` lists configurable restaurants. `GET/PUT /api/v1/host/restaurants/{restaurantId}/floor-configuration` reads/writes the layout. `POST /api/v1/host/queues/{queueId}/enable-seating` activates SEATING. Next.js proxies only these exact paths.
- **Write contract.** The PUT body is exactly `{expectedLayoutVersion,zones,tables,connections}` with existing rows by `id`, new rows by request-local `key`, and references as exactly `{id}` or `{key}`. Status, version, busy and approval fields are server-owned and rejected. Limits are 128 KiB, 20 zones, 200 tables and 1000 connections. Every existing zone, table and connection must be resubmitted; omission is a 400. The response is the committed snapshot plus `created.zones/tables` key→ID mappings.
- **Safety.** Inside one transaction: grant check → floor row create/lock → grant recheck (`FOR SHARE`) → version check → lock all restaurant tables in UUID order → reread busy/history state → validate the final graph → apply only changed fields → increment `layout_version` once → append audit → record the Feat 4 inventory snapshot (`RecordFloorConfigurationSnapshot`). Any failure rolls back everything. A no-op save writes nothing and keeps the version.
- **Busy and history.** A table with HELD/OCCUPIED/DIRTY/CLEANING status or an unreleased member claim cannot change capacity, code, zone or service state. Its incident connections cannot change, and its zone cannot be deactivated (409 `TABLE_BUSY`). Position-only edits and zone renames are allowed and still advance the layout version. Tables with any membership or connection history cannot change zone (409 `HISTORY_PROTECTED`); they are retired instead. Nothing is deleted. Existing member rows gain an immutable `table_code_snapshot` (backfilled, then filled by insert trigger), so history keeps the label used at seating time after a rename.
- **Activation.** This is a separate confirmed action needing both the queue grant and the configuration grant. An identical successful request replays before version validation; the same key with a changed body returns 409 `IDEMPOTENCY_CONFLICT`. An already SEATING queue is an authorized no-op. Otherwise the request checks the layout version, then uses the CLI's shared rules (`activateLockedQueue`: an active-zone table and no CALLED ticket), appends an `ENABLE_SEATING` audit row and records the request. Saving a layout never changes the mode. There is no disable route.
- **UI.** `/host/floor/setup?restaurantId=…` offers labelled forms/lists for zones and tables, a connection picker with combined-seat preview, client previews of server rules, unsaved-change guards (`beforeunload` and in-app link confirmation) and a separate `<dialog>` confirmation for activation. On a stale save it keeps local edits. It shows what changed and requires an explicit choice: reapply (a three-way merge that reports conflicting fields) or discard. A "Floor setup" link appears on the Restaurant floor page only for configuration-granted Hosts.

## Executed cases

| STS | Actual verification |
|---|---|
| F01 | `TestF19ConfigurationPermissions`: anonymous 401; Customer, queue-only Host, ungranted Host and foreign restaurant 403; malformed ID 404. Missing CSRF and foreign Origin are 403 with no write. No grant route exists. Revocation returns 403. CLI refuses a Customer, wrong database and production without consent. Browser F19 case 4 shows no setup link or self-grant action and API 403s for an ordinary queue Host. |
| F02 | `TestF19CreateApprovedPairAndPersist`: keyed creation of Terrace/Private, T4(6), T5(4), T7(8) and the T4–T5 edge. IDs are assigned once (replay is stale), version 1→2, audit and snapshot are written atomically and approval is attributed. A fresh service instance reads the same layout and the queue stays MANUAL. After activation, ten people match T4+T5 (10 seats). T7 alone has no candidate, T4+T7 is `TABLES_NOT_CONNECTED`, and a real hold succeeds. Browser F19 case 1 builds the same layout through the web, restarts the API container via `S3_RESTART_API_SCRIPT` and reloads persisted values. |
| F03 | `TestF19Parse*`, `TestF19PlanRejectsInvalidGraph` (unit) and `TestF19InvalidEditsRollBack` (DB): capacity 0/9/4.5, positions, duplicate codes (case-insensitive), omissions, self/cross-zone/duplicate edges, unknown refs/fields, server status and limits all return 400 with a full-table dump unchanged. An isolated new table and an atomic code swap are accepted. |
| F04 | `TestF19BusyTablesAndHistoricalLabels`: capacity/code/service/edge/zone-disable edits are 409 `TABLE_BUSY` with no write in HELD, OCCUPIED, DIRTY and CLEANING. A position-only edit advances the version and keeps claims/states. After cleaning, a rename succeeds while member labels and operations history keep `T4`. A zone move of that table is `HISTORY_PROTECTED`. Browser F19 case 3 shows the busy explanation, disabled controls, client block and a server 409 for a direct API edit. |
| F05 | `TestF19ConcurrentWritersAndCallRace`: two same-version writers give exactly one 200 and one `STALE_LAYOUT`, one audit row and one version step. Three rounds of a call/hold racing a T4–T5 edge retirement produce either a held group (edit refused `TABLE_BUSY`) or a retired edge (call refused `TABLES_NOT_CONNECTED`), never a partial group. Repeated runs logged both outcomes. |
| F06 | `TestF19WebSeatingActivation`: missing configuration or queue grant 403; invalid bodies 400; missing CSRF 403; active CALLED 409 `CALL_IN_PROGRESS` with MANUAL kept; stale version 409. Valid activation changes only the mode, writes one audit row and leaves tickets unchanged. An identical replay returns the same body, a changed intent 409, and an already-SEATING queue a no-op. No disable route exists. A floor without an active-zone table is 409 `FLOOR_NOT_READY`. |
| F07 | `TestFloorConfigurationMigrationPreservesSeatingHistory`: populated S1/S2 rows (ACTIVE assignment, members, event, edge) are unchanged by 0009 and its rerun. Labels backfill to T4/T5, no grant/audit rows appear and labels are immutable. `TestFloorMigrationPreservesLegacyRows` now expects nine versions and no grants. `TestF19AuditFailureRollsBack`: injected audit or snapshot failures return generic 500 with no partial write (dump unchanged, no request record). |
| F08 | Browser F19 cases 1–4: keyboard zone creation, labelled controls, 360px without horizontal overflow, separate activation dialog with Cancel and Confirm, stale save with change list, preserved edits and explicit "Reapply my edits", unsaved-change navigation confirmation, busy restrictions, no auto-enable on save and no setup for an ordinary Host. |

## Commands and results

Environment: Windows 11 host. PostgreSQL 18.6 ran in a disposable Docker container. Integration tests used the `dinequeue_feat5_test` database; browser tests used a separate migrated/seeded `dinequeue_feat5_browser_test` with `provision-floor` for the demo queue. The API ran as a Linux build in a disposable container on 127.0.0.1:18085 (development origin settings). The production-built Next.js app ran on `http://localhost:3015` against Chrome (`F01_BROWSER_CHANNEL=chrome`). No public deployment or Cloud SQL was touched. Credentials were generated per run and are not recorded.

```sh
# apps/api, TEST_DATABASE_URL set only to the isolated database
go vet -tags=integration ./...
go test -tags=integration -race -count=1 -v ./...        # inside golang:1.26.10-bookworm
go test -tags=integration -count=5 -run TestF19ConcurrentWritersAndCallRace -v ./internal/queue
# operator CLI against the disposable browser database
db grant-floor-configuration --restaurant-id=<uuid> --host-id=<uuid> --confirm-database=dinequeue_feat5_browser_test
db revoke-floor-configuration --restaurant-id=<uuid> --host-id=<uuid> --confirm-database=dinequeue_feat5_browser_test
# apps/web
npm test && npm run lint && npm run typecheck && npm run build
npx playwright test floor-setup.spec.ts
npx playwright test readiness.spec.ts
npx playwright test --grep-invert '^L7 readiness: skip unavailable party'
```

- **Go (Go 1.26.10 linux/amd64, race, PostgreSQL 18.6):** vet passed. **145 top-level tests and 83 subtests passed**, no failures, no skips (exit 0). This includes 7 new F-19 integration tests, 6 new F-19 unit tests and 1 new migration test.
- **Web:** **42 unit tests passed** (4 new), no failures or skips. Lint, typecheck and production build passed.
- **Browser, final build:** the new F-19 file passed **4/4**. Readiness passed **1/1**. The remaining suite had **56 passed, 1 failed** (6.6 min), including H12, which restarts the API container. The failure is the pre-existing intermittent `operations-report.spec.ts` case described below.
- **CLI:** grant (false → true), repeated grant (true → true), revoke (true → false) and refusals for a Customer, wrong database and missing flags behaved as designed. The production-consent path could not run locally because the existing config requires `sslmode=verify-full` in production. It is covered by `TestF19ConfigurationPermissions`.

## Baseline, intermediate failures and open issue

- **Baseline reproduction (retrospective, not committed RED):** a temporary probe in a throwaway worktree of `75c2cc3` called `POST …/enable-seating` and `GET …/floor-configuration` as a granted Host. Both returned **404**. The same probe on the working tree passed. No committed RED-before-GREEN sequence is claimed; the unit and integration tests were written alongside the implementation.
- The migration-count test failed with `versions 9` after adding 0009, as expected. It now expects nine and checks that no grants are created.
- The first concurrency run expected only `STALE_PREVIEW` when the edit won; the call actually refused with `TABLES_NOT_CONNECTED`, which is also a safe whole refusal. The assertion now accepts either and still checks claims, states and edges.
- `-race` cannot build on the host (32-bit MinGW), so race runs used the Go container.
- Browser harness: bundled Playwright Chromium was absent, so installed Chrome was used. The initial `psql` shim did not forward `PG*` variables, so 6 legacy fixture cases failed; after forwarding they passed (8/8 retest). A stale Next.js server briefly served from a rebuilt `.next` directory; those runs are discarded.
- Real UI defect found and fixed: approved-pair labels followed UUID order, so a reloaded page could show "T5 + T4". Labels now sort by table code.
- **Open (pre-existing, not fixed here):** `S3 operations: real manual outcome…` in `operations-report.spec.ts` intermittently fails at the analytics assertion: 1/8 with the Floor setup link added to the operations pages, and 2/12 after that change was withdrawn, so those pages are identical to staging. The snapshot shows the native form submission reloading the page, consistent with clicking *Apply filters* before hydration after client navigation. It is not caused by F-19 code, but it was **not** verified against a separate baseline build. It needs an owner and retest in the Feat 4 test.

Logs (outside the repository): `D:\tmp\dq-s3-feat5-logs\` — `go-race-final`, `baseline-red`, `baseline-green`, `web-checks`, `cli-grant`, `browser-f19-run1..3`, `browser-f19-final`, `browser-full`, `browser-retest`, `browser-report-repeat`, `browser-report-repeat3`, `browser-final-readiness`, `browser-final-full`. Screenshots: `D:\tmp\dq-s3-feat5-evidence\` (local `http://localhost:3015`, not a public URL).

## Not done

Teammate review, commit, staging integration, deployment and public smoke are not performed. Committed-SHA CI evidence is pending. Cloud Run enablement of 0009 still needs the reviewed backup/forward-fix procedure in the UI/API/data contract §6.
