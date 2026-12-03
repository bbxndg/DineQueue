# Sprint 3 UI, API and data contract

DQ-S3-1.0 proposed for [#55](https://github.com/bbxndg/DineQueue/issues/55), 27 November 2026 ICT. Implements the design detail for [AC-01–10](sprint3-contracts.md); no endpoints or migrations below are claimed implemented. Prefix all API paths with `/api/v1`. Next.js must proxy only the exact reviewed same-origin paths; never add an unrestricted backend proxy.

## Shared protocol and responsibilities

Handlers authenticate, enforce role, parse strict bounded inputs and map errors; services authorize scope and own business rules/transactions; repositories execute parameterized owner/scope-filtered queries using the passed transaction. Private responses use `Cache-Control: no-store`. Existing error envelope `{error:{code,message,requestId}}` remains. Use 400 VALIDATION_ERROR, 401 UNAUTHENTICATED, 403 FORBIDDEN, 404 NOT_FOUND, 409 STALE_PREVIEW/INVALID_TRANSITION as appropriate, and generic 500 INTERNAL_ERROR without SQL or secrets. Match the existing auth middleware's exact code strings where it already defines them.

Queries allow only documented keys, each once. Reject malformed UUIDs/dates, impossible calendar dates, unknown keys, duplicate keys and range violations. Bounded read timeout and existing request/rate controls remain. Cookie-authenticated writes require exact Origin and CSRF; hiding a button is not authorization. Check grants before querying private target records, including idempotency replay. Reuse existing session, logout and secret configuration.

Dates are stored restaurant-local service dates, not browser-local days. Return instants as RFC3339 UTC with PostgreSQL microsecond precision; the UI formats them in the restaurant's IANA timezone. Never serialize a date-only value through a browser UTC conversion. Changing filters resets cursor/list; reset after authorization/session changes too.

## 1. Customer history and status

| Method/path | Inputs | Success / access |
|---|---|---|
| GET `/me/queue-entries/history` | limit default 20, integer 1–50; optional cursor | 200 `{tickets:Ticket[],nextCursor:string|null}`; CUSTOMER session only |
| GET `/me/queue-entries/{entryId}` | Existing owned detail | Existing Ticket, foreign/missing 404; unchanged access |
| GET `/me/queue-entries/active` | Existing active-list contract | Existing list extended with own status fields after F-17 implementation |

History Ticket retains `id,queueId,ticketCode,serviceDate,partySize,isReady,status,joinedAt,queueName,restaurantName,timezone`. IDs support owned navigation and are permitted only in authenticated private responses. No owner ID, email, password/session data or staff-only notes. Lists are arrays, never null. Return only COMPLETED/CANCELLED/NO_SHOW. Register `history` before `:entryId` to avoid dynamic-route capture.

Pagination: cursor is an opaque base64url encoding of `{v:1,joinedAt:<RFC3339 microsecond instant>,id:<canonical UUID>}`; maximum encoded length 512 bytes. Reject unknown/missing/duplicate cursor properties, unsupported version, invalid timestamps, noncanonical UUID and invalid encoding. Preserve all DB timestamp precision in the server-generated boundary; JS Date millisecond truncation must not define the cursor. Owner + terminal predicate applies before `(joined_at,id) < (:time,:id)`, ordered descending on both. Fetch limit+1 and construct nextCursor from the last returned item only when an extra row exists. This is keyset traversal, not a frozen snapshot: rows becoming terminal above the boundary require a fresh first page. Cursor possession confers no access to the row it names. Do not hold a database transaction across HTTP requests.

F-17 adds `position:number|null`, `positionReason:READY_ORDER|NOT_READY|TABLE_DEPENDENT|NOT_WAITING`, `estimate:{available:false,minutes:null,reason:INSUFFICIENT_DATA}`, and server `observedAt` to owned reads. A Ready WAITING MANUAL row receives the 1-based count defined by AC-06; compute rank and the ticket from one consistent read snapshot. All other cases use null and the specified reason. No new status, readiness policy or database columns are needed.

UI `/my-queue/history`: heading, terminal status text, code, party size, queue/restaurant, service date and joined time; newest joined first; Load more; link to existing owned detail; Back to My Ticket. An initial failure shows Retry. A later page failure keeps already loaded rows and the same cursor for retry. Disable duplicate requests and discard results after unmount, auth change or a newer reset. On 401 clear protected data and route to login; on 403 clear the view. No history polling is required. `/my-queue` keeps the existing visible-page refresh coordinator and shows position/estimate explanatory text without announcing every poll to screen readers.

Data: read existing queue_entries and joins. No event, terminal timestamp or index backfill is required. Consider an owner/status/joined_at/id index only after an isolated populated-data query-plan check; use a new SQL migration if justified. Never rewrite 0001–0006 or startup AutoMigrate.

## 2. Additional queue/counter

Reuse authenticated queue list, Customer join and Host queue/floor routes. Operator setup takes restaurant, queue name, distinct prefix and explicit Host grants. Validate ownership, active restaurant and unique queue identity. Rerun finds the same provisioned queue and preserves its sequence/grants; any requested incompatible existing configuration must fail for explicit review, not silently overwrite. Proposed operator interface: `db provision-queue --queue-id=<UUID> --restaurant-id=<UUID> --name=<name> --prefix=<prefix> --host-id=<UUID> --confirm-database=<name>` with an explicit production acknowledgement, following existing DB-tool safeguards. This command is implemented in Feat 3 on `feat3/sprint3-queues-customer-status`. See [implementation and local verification](../testing/sprint3-queues-status-results.md) for current evidence. The fixed queue UUID is the idempotent identity; reject incompatible existing values without updating them. UI queue selection changes the scoped data source and clears old selections/pending previews. No new anonymous discovery, ownership parameter or Host self-grant route. Existing counter and grant schema stays authoritative.

## 3. Staff history and metrics

| Method/path | Inputs | Success |
|---|---|---|
| GET `/host/queues/{queueId}/history` | from, to, optional zoneId, limit default20 range1–50, cursor | `{items:OperationHistoryItem[],nextCursor:string|null,timezone,from,to,excludesUnassigned:boolean}` |
| GET `/host/queues/{queueId}/operations-report` | from, to, optional zoneId | `{queueId,timezone,from,to,zoneId,generatedAt,counts,metrics,coverage}` |

Both require a current queue grant. from/to are required inclusive YYYY-MM-DD, from<=to, maximum 31 local calendar days. Resolve timezone from the queue's restaurant. Compute `[from local midnight, day-after-to local midnight)` as instants using timezone rules, not a fixed 24-hour assumption. Invalid filters return 400; ungranted queue 403; a well-formed foreign/missing zone returns generic 404 after queue authorization. Reject cursors from another filter set; include normalized filter scope in the validated cursor envelope. History is descending occurrence time + stable event key, with a keyset cursor and limit+1 as for Customer history.

OperationHistoryItem: `eventKey,ticketCode,partySize,action,occurredAt,tableCodes,origin`. No customer identity or free text. Events retain their stored action/time; `origin=EVENT`. Legacy terminal tickets lacking events get at most one explicitly labelled `LEGACY_TICKET` outcome item using joinedAt as the available record time, never called an inferred completion time. Stable key includes source kind plus record UUID. Zone-filtered history excludes legacy/unassigned items and says so. Private event keys are not returned by public display. Pagination must not duplicate an event via member joins.

UI `/host/history` and `/host/analytics`: granted queue selector, explicit date range, optional zone, filter/reset, history Load more, counts, durations with units/sample counts/exclusions, coverage explanation, no-data and retry. No automatic export or cross-queue aggregation. Failed reload retains a labelled stale snapshot; scope denial clears protected data. Dates/filter choices remain visible with the result.

### Cohorts and formulas

Ticket outcomes use stored service_date in the range, selected queue and terminal state as of generatedAt. Zone-filtered ticket/assignment metrics require an assignment to that zone; unassigned manual/cancelled records are excluded and disclosed. Count distinct tickets/groups before joining table members. Operational event history uses event time within the local interval instead of the ticket-service-date cohort; the UI labels these different filters/cohorts. Current waitingCount is a separate as-of count, not historical throughput.

| Metric | Formula / denominator and omissions |
|---|---|
| counts.completed/cancelled/noShow | Distinct tickets per terminal status in service-date cohort. COMPLETED is not dining checkout. |
| counts.seatedGroups / closedGroups | Distinct assignments with seated_at / closed_at respectively in the local instant interval; a 2-table group counts once. |
| waitSeconds | called_at − joined_at for called cohort tickets; valid nonnegative complete pairs only. |
| holdToSeatSeconds | seated_at − held_at for groups seated in the interval; valid nonnegative pairs only. |
| diningSeconds | closed_at − seated_at for groups closed in the interval; valid nonnegative pairs only. |
| cleaningSeconds | cleaned_at − cleaning_started_at for groups cleaned in the interval; active cleaning not completed is excluded. |
| turnoverSeconds | cleaned_at − closed_at for groups cleaned in the interval, including DIRTY delay. |
| noShowRate | NO_SHOW tickets that were called / called tickets with known terminal disposition in the service-date cohort; null if denominator zero. |
| occupiedTableSeconds | Per assignment member, overlap of `[seated_at, closed_at or generatedAt)` with local interval, summed once per physical table; never count HELD as occupied. |
| utilization | occupiedTableSeconds / in-serviceTableSeconds only with complete configuration coverage and a nonzero denominator. Otherwise null with explicit reason. This is wall-clock in-service table utilization, not opening-hours or revenue utilization. |

Duration result is `{meanSeconds:number|null,sampleCount,excludedCount}`; omit invalid/incomplete pairs from the mean and count exclusions explicitly. No samples gives null, not zero. Rate includes numerator/denominator. Percent is fraction ×100 displayed with a percent label; never divide by zero.

Coverage: persist forward-effective table inventory snapshots from the configuration migration and every accepted edit, including restaurant, table identity, zone, in/out-of-service state, effective instant and layout version. A removed/retired resource is preserved as history. For any reporting interval preceding the earliest complete restaurant snapshot, `coverage.complete=false`, utilization=null and reason=HISTORICAL_CONFIGURATION_UNAVAILABLE. Do not backdate snapshots to pretend the denominator is known. For complete coverage, sum time when each table was in service and in the selected zone. A queue-specific utilization report returns null reason=SHARED_FLOOR_DENOMINATOR_UNDEFINED while floor tables are shared by multiple queues; occupiedTableSeconds remains queue-scoped. A later restaurant report would need a separately reviewed cross-queue grant.

Reconciliation fixture: two called tickets wait 120/240 seconds and one cancelled uncalled ticket produce wait mean180, sampleCount2, excludedCount1. One ten-person assignment across T4/T5 occupied for600 seconds gives seatedGroups1, occupiedTableSeconds1200. If the only two in-service tables are both covered for1200 seconds, denominator2400 and utilization50%; missing configuration history produces null. A group closed at10:00 and cleaned at10:10 with cleaning starting10:06 yields turnover600 seconds and cleaning240 seconds.

### Feat 4 implementation details — 30 November 2026

The working implementation uses a read-only REPEATABLE READ transaction for authorization, timezone/zone resolution and report reads. History cursor version 1 binds queue/from/to/zone and the last `(occurredAt,eventKey)`; a cursor is only a position and never grants access. `limit` accepts canonical integers 1–50. Unknown/duplicate query keys and report-only pagination parameters are rejected. Responses are private `no-store` reads and never run hold expiry or other lifecycle writes.

Report calculations now execute in PostgreSQL and return one fixed-size JSON totals row. Ticket counts and waiting/unassigned totals remain separate from assignment milestones; membership contributes only a per-assignment occupancy multiplier. Duration aggregates retain their defined samples/exclusions. Inventory spans and the in-service denominator are also aggregated in the same read-only transaction; Go no longer loads matching ticket, assignment or inventory lists to calculate a report.

The client validates rate arithmetic (`value = numerator / denominator`) and non-null utilization (`occupied / inService`) with relative tolerance `1e-9`. An inconsistent response enters the existing stale/error path. History uses a persistent polite status region to announce successful initial/additional loads and the end of history. Load more retains its DOM control and keyboard focus when exhausted, using `aria-disabled` with a guarded click handler to prevent further requests.

Migration `0008_operations_reporting.sql` adds complete forward-effective inventory snapshots and reporting indexes. It captures only the inventory observed when the migration runs. Guarded CLI floor provisioning records a snapshot in the same floor-locked transaction when it actually creates inventory; an unchanged rerun creates none. Future web floor edits must call the same snapshot helper in their configuration transaction. Reporting reads the latest snapshot at/before the requested start and changes within the interval. There is no historical backfill or new configuration permission implied by this feature.

Duration exclusions count missing/invalid pairs in the selected cohort: uncalled service-date tickets for wait; held-in-range groups not seated for hold-to-seat; seated-in-range groups not closed for dining; started cleaning or checked-out groups not yet cleaned for cleaning/turnover. Completed samples belong to the respective end-milestone interval. Occupancy ends at the earlier of checkout, report generation and requested interval end. Shared-floor utilization is conservatively unavailable when multiple queues belong to the restaurant, including inactive queues; queue-specific occupied time is still returned.

History table codes resolve retained table identities from current inventory; codes have no edit route in this increment. The later configuration feature must preserve historical labels when introducing renames. Read-only history excludes legacy tickets with events, preventing a synthetic outcome from duplicating recorded events. The UI presents an explicit zone-exclusion notice and report exclusion count.

Implementation and actual checks are recorded in [Feat 4 results](../testing/sprint3-operations-results.md); teammate review and release are separate from local execution.

## 4. Public display

1 December 2026 user-authorized extension: show all CALLED codes, latest called_at first (ID tie-break), and all WAITING codes in joined_at/ID order from the same SQL snapshot. Highlight the latest call and retain other calls; seated/completed, cancelled and no-show tickets are excluded. Waiting order is not a promise of next call: readiness and available tables still control selection. Only code/status and serviceDate are public; no names, IDs, party sizes, readiness or clock timestamps. Existing display settings, default-off and polling/error behavior remain.

| Method/path | Inputs | Success / access |
|---|---|---|
| GET `/public/displays/{slug}/now-serving` | slug `[a-z0-9][a-z0-9-]{2,63}` | 200 `{tickets:[{ticketCode,status:"CALLED",serviceDate}],waiting:[{ticketCode,status:"WAITING",serviceDate}]}`; no auth required; disabled/missing404 |
| PUT `/host/queues/{queueId}/display-settings` | expectedVersion, enabled, slug | Configuration grant + queue grant; 200 `{enabled,slug,version}` |

Page `/public/now-serving/{slug}`. Distinct globally unique slugs and enable flag/version live in a new queue-display configuration table, disabled by default. Claiming a slug is not an authorization mechanism. Enable settings require CSRF/Origin, current version and scoped permission. Duplicate slug/stale version returns409. Public reads use a dedicated field allowlist, no cookies/CSRF token/private DTO fields. No store/cache of current-call data in the browser or shared HTTP caches. Rate and timeout controls still apply. No matching display is publicly discoverable from a private queue ID.

Implementation notes (Feat 6, local, uncommitted at the time; see [public display results](../testing/sprint3-public-display-results.md)):

- `GET /host/queues/{queueId}/display-settings` is added for the Host settings page, with the same configuration + queue grants as PUT. Both return `{enabled, slug, version}`; with no settings row it is `{enabled:false, slug:null, version:0}` (default off), and the first PUT uses `expectedVersion:0`.
- PUT body is exactly `{expectedVersion, enabled, slug}` (integer >= 0, boolean, valid slug); unknown, duplicate or missing keys are 400 `VALIDATION_ERROR`. Conflicts are 409 `STALE_SETTINGS` (version) and 409 `DISPLAY_SLUG_TAKEN` (another queue holds the slug).
- A slug that has the canonical UUID shape is rejected (400 on settings and on the public read) even though it matches the character pattern, so a display can never be addressed by a private queue or other ID.
- Public errors use the existing envelope `{error:{code,message,requestId}}`; `requestId` is the per-request correlation value, not a private record identifier.
- The public page reads with `credentials:'omit'` and keeps polling after a 404 (shown as not available), so a kiosk recovers if the display is re-enabled. The public route keeps the existing 5 s request deadline and, after review, a per-IP limit of 120 requests/minute (429 `RATE_LIMITED`, `Retry-After`); see DEC-047 for the proxy-IP caveat.
- Every accepted settings change appends a row to `queue_display_audit` (migration 0012) in the same transaction; an audit failure rolls the change back.

## 5. Floor setup and seating activation

| Method/path | Inputs | Success / access |
|---|---|---|
| GET `/host/restaurants/{restaurantId}/floor-configuration` | Restaurant UUID | 200 `{restaurantId,layoutVersion,zones,tables,connections}`; configuration-granted HOST |
| PUT same path | expectedLayoutVersion, zones, tables, connections | 200 complete committed snapshot with advanced layoutVersion |
| POST `/host/queues/{queueId}/enable-seating` | expectedLayoutVersion, idempotencyKey | 200 `{queueId,operationsMode:"SEATING",layoutVersion}`; configuration + queue grants |

Configuration response includes zones `{id,name,isActive}`, tables `{id,zoneId,code,capacity,status,positionX,positionY,version}` and canonical connections `{zoneId,tableLowId,tableHighId,isActive}`. The PUT replaces the submitted configuration snapshot atomically but does not delete omitted resources: reject omissions with 400 and require explicit retirement. New rows omit ID and use a request-local key; connection endpoints/zone references may use those keys. Existing rows use immutable UUIDs. Reject ambiguous/missing refs and duplicate logical rows. The server generates UUIDs; response resolves keys into canonical IDs. Do not permit client-defined operational status: editable table field is `inService:boolean`, mapped by service to AVAILABLE/OUT_OF_SERVICE only when idle. Never accept HELD/OCCUPIED/DIRTY/CLEANING or version values as authoritative state.

Label length is measured in Unicode code points after trimming, matching the backend; browser UTF-16 length and native `maxLength` must not truncate otherwise valid labels. Long labels and display addresses remain readable without horizontal page overflow at 360px. New tables receive a suggested position with space from existing tables in the selected zone; this never creates an approved connection. Dense or manually overlapping layouts remain valid: Map view explains overlaps and offers List view for individual selection. Connection lines follow the same clamped card centers on resize; saved coordinates are not rewritten for display.

Limits: JSON 128 KiB, at most 20 zones / 200 tables / 1000 edges per restaurant in this UI version. Reject unknown/duplicate fields, nonintegral version/capacity, blank or overlong names/codes (zone 100, table 20), duplicate trimmed names/codes, capacity outside 1–8, nonfinite or out-of-range 0–100 coordinates, self/duplicate/cross-zone/cross-restaurant edges and inactive endpoint approvals. Canonicalize UUIDs and low/high edge order; adjacency is always explicitly confirmed by Host, not inferred from positions. New tables start AVAILABLE only in active zones; inactive-zone tables start OUT_OF_SERVICE. Layout can contain disconnected tables; only an attempted combined set must be connected, so do not reject every isolated table in setup.

Busy policy: if a table has an unreleased member claim or operational state HELD/OCCUPIED/DIRTY/CLEANING, reject edits to that table's capacity/code/zone/in-service state and edits to its incident approved edges; position-only changes and zone display-name changes are allowed under the layout lock. Deactivating a zone is refused if any member is busy. Never hard-delete a table/zone/connection referenced by history. Retire idle tables to OUT_OF_SERVICE; retain identities, member capacity snapshots and historical edge/configuration snapshots. Queue actions with a prior layoutVersion must refetch even after position-only edits.

Transaction order: recheck grants inside transaction; create/find the restaurant floor serialization row; lock floor → affected queues in UUID order when activation/queue policy is involved → entries/assignments → tables in UUID order. Follow the existing seating coordinator order; inspect any path taking more than one lock before implementation. Check expected layout version after lock; validate the entire final graph and busy membership from DB. Update only configuration fields and affected table versions, increment layout version once and record audit/snapshot in the same transaction. On any validation/update/audit failure roll back all writes. Two edits with the same version permit one winner; an overlapping call/edit cannot leave a partial group or invalid claim.

The exact PUT body is `{expectedLayoutVersion,zones,tables,connections}`. An existing zone is `{id,name,isActive}`; a new zone is `{key,name,isActive}`. An existing table is `{id,zoneRef,code,capacity,inService,positionX,positionY}`; a new table substitutes `key` for `id`. A reference is exactly one of `{id:<UUID>}` or `{key:<request-local-key>}`. Connections are `{zoneRef,tableARef,tableBRef,isActive}`. New keys match `[a-z][a-z0-9-]{0,31}`, are unique within the request and resolve only within the same resource type/restaurant. Neither `id` plus `key` nor server-only status/version is accepted in a write row. Existing resource rows must all be submitted, including retired ones. Return the committed configuration plus `created:{zones:[{key,id}],tables:[{key,id}]}` so the UI replaces temporary keys without guessing. Table membership and operational status are always reread from DB.

The exact PUT body is `{expectedLayoutVersion,zones,tables,connections}`. An existing zone is `{id,name,isActive}`; a new zone is `{key,name,isActive}`. An existing table is `{id,zoneRef,code,capacity,inService,positionX,positionY}`; a new table substitutes `key` for `id`. A reference is exactly one of `{id:<UUID>}` or `{key:<request-local-key>}`. Connections are `{zoneRef,tableARef,tableBRef,isActive}`. New keys match `[a-z][a-z0-9-]{0,31}`, are unique within the request and resolve only within the same resource type/restaurant. Neither `id` plus `key` nor server-only status/version is accepted in a write row. Existing resource rows must all be submitted, including retired ones. Return the committed configuration plus `created:{zones:[{key,id}],tables:[{key,id}]}` so the UI replaces temporary keys without guessing. Table membership and operational status are always reread from DB.

The exact PUT body is `{expectedLayoutVersion,zones,tables,connections}`. An existing zone is `{id,name,isActive}`; a new zone is `{key,name,isActive}`. An existing table is `{id,zoneRef,code,capacity,inService,positionX,positionY}`; a new table substitutes `key` for `id`. A reference is exactly one of `{id:<UUID>}` or `{key:<request-local-key>}`. Connections are `{zoneRef,tableARef,tableBRef,isActive}`. New keys match `[a-z][a-z0-9-]{0,31}`, are unique within the request and resolve only within the same resource type/restaurant. Neither `id` plus `key` nor server-only status/version is accepted in a write row. Existing resource rows must all be submitted, including retired ones. Return the committed configuration plus `created:{zones:[{key,id}],tables:[{key,id}]}` so the UI replaces temporary keys without guessing. Table membership and operational status are always reread from DB.

Activation is a separate confirmation displaying queue, restaurant and irreversible MANUAL→SEATING policy. Reuse existing CLI service checks: floor exists with a usable active-zone table, queue grant and no CALLED ticket. New route also checks configuration grant and expected layout version. Never auto-enable on Save. Recheck authorization, replay a successful identical action key before version validation, then validate a new intent against the current layout. Already-SEATING is an authorized idempotent no-op; no disable route or rollback to old incompatible binaries is introduced. Use the existing scoped action-key semantics for activation; changed intent with same key 409. No claim that the CLI already exposes this HTTP service.

Data migrations: new `restaurant_configuration_grants` with restaurant/user FKs, unique pair, active flag and audit timestamps; grant provisioning is operator-only and assigns no one by default. New append-only configuration audit/snapshot storage records actor, action, layoutVersion and effective time; no passwords/tokens/free-text customer data. Floor inventory remains in existing tables. All mutations use explicit versioned SQL migrations with populated S1/S2 preservation tests, no edits of applied migrations, no startup AutoMigrate. Grant/enablement/configuration changes persist across restart and must be part of backup/compatible-deploy review.

UI `/host/floor/setup?restaurantId=...`: Configured Host navigation; form/list for zones and tables, explicit connection picker with capacity preview, dirty-state warning and Save. Show busy restrictions before submission but enforce them on server. Successful save replaces local versions with returned snapshot. Stale 409 keeps local edits for inspection, fetches current data and requires user reconciliation; no silent overwrite/retry. Activation has a distinct confirmation and requires current queue/floor state. A normal queue Host sees operations without setup permission, with no self-grant action.

### Feat 5 implementation details — 30 November 2026

Implemented in the working tree on `feat5/sprint3-floor-setup`; teammate review is pending. These details refine §5 without changing S1/S2 transitions.

- Additional read: `GET /host/restaurants` returns `{restaurants:[{id,name,timezone}]}` for active configuration grants only. Configuration responses add `restaurantName`, `timezone`, per-table `inService` (status ≠ OUT_OF_SERVICE), `busy` and `zoneLocked`, and `queues` (this restaurant's queues the caller already holds a queue grant for, with `operationsMode`). Unknown and ungranted restaurants both return 403; a malformed ID returns 404.
- Errors: 400 `VALIDATION_ERROR` carries a fixed explanatory message. 409 codes are `STALE_LAYOUT` (layout version mismatch for save or activation), `TABLE_BUSY`, `HISTORY_PROTECTED`, `FLOOR_NOT_READY`, `CALL_IN_PROGRESS` and the existing `IDEMPOTENCY_CONFLICT`. No SQL text is returned.
- Validation refinements: names and codes are trimmed, control characters are rejected, and uniqueness ignores letter case (retired tables keep their codes). A new connection must be submitted active. An active connection needs both tables in service in an active zone of the connection. An in-service table in an inactive zone is rejected, so the UI takes idle tables out of service and retires their connections when a zone is deactivated. A table with any membership or connection row cannot change zone (`HISTORY_PROTECTED`). Rule order: shape/references (400) → busy/history (409) → final graph (400). A save with no field changes writes nothing and keeps the layout version.
- Zone-name and table-code unique constraints are `DEFERRABLE INITIALLY IMMEDIATE` and deferred inside a configuration edit, so codes can be swapped atomically.
- Historical labels: `seating_assignment_tables.table_code_snapshot` is backfilled from current codes in 0009, filled on every insert by trigger and immutable. Operations history reads it instead of the current table code.
- Activation recheck order: queue grant, configuration grant, replay, floor→queue lock, locked configuration-grant recheck, replay, already-SEATING no-op, version check, then the CLI's shared `activateLockedQueue` rules. A missing floor row is reported as `FLOOR_NOT_READY`.
- Audit: append-only `floor_configuration_audit` (UPDATE rejected by trigger) records actor, `UPDATE_LAYOUT`/`ENABLE_SEATING`, layout version, queue for activation and change counts only.

Evidence: [Feat 5 results](../testing/sprint3-floor-setup-results.md).

## 6. Verification and deployment boundary

Use existing Go unit/integration/race, web unit/lint/type/build and production-built browser regression paths. Isolated disposable `_test` database and synthetic credentials only; no destructive integration test against public Cloud SQL. Record exact commands, date, tested SHA, counts, exit code and CI URL after execution. A proposed test name is not a result. Load testing stays local with documented workload/hardware; public smoke checks only authorized synthetic workflows and persistence. Layout/grant migrations and public display default-off behavior require reviewed deploy/forward-fix procedures before enabling them on Cloud Run.


### User-directed combination policy, 1 December 2026

As recorded in the decision register, three collinear tables cannot be selected or recommended together; approved adjacent pairs and non-collinear connected triples (including L groups) remain eligible. The API uses authoritative stored positions for this additional suitability check, including transactional Call & Hold revalidation. Existing approved-edge, availability, zone and capacity requirements remain in force. The localhost M grid was explicitly configured with immediate horizontal/vertical neighbors; no edge spans its center aisle. Map cards have an inset from the border, and localized hold deadlines are deferred until after hydration so server/browser timezone differences do not cause a text mismatch.


### Visual position editing — user request, 1 December 2026

`/host/floor/setup` now exposes zone-scoped draft dragging through Pointer Events (mouse/touch), pointer capture/cancel, arrow keys and optional 5% snapping. Shift moves by 10 coordinate units; without snapping arrows move by one. All coordinates remain bounded to 0–100. Escape restores the draft position at drag start. Moving a busy table edits only its position; existing server permission, busy-field and stale-layout checks still apply to Save. No drag action writes directly to the API or creates/removes approved edges. Advanced position inputs remain available in collapsible table details. Existing unsaved-navigation warnings, explicit Save/Discard, connection picker and separate seating activation are reused.

### Floor setup quick seat editing — 3 December 2026

User-requested convenience: Add table here selects the new draft table immediately and exposes its capacity selector (1–8 seats) above the map. Selecting any existing table exposes the same control, disabled for busy tables or while saving/stale. Edits share the existing draft and validation with the detailed form; Save changes remains the only persistence action. New tables retain the initial two-seat default. No API, grant or transaction changes.

Local verification: lint and typecheck passed. Playwright on localhost verified auto-selection, changing 2 to 8 seats in the draft/map, Edit table details focus, 1280px/360px overflow checks and reload discarding unsaved edits. The test used a temporary Host session, removed afterward; no layout was saved. The repository browser save/persistence assertion was extended for 6 seats but was not run in this task. Screenshots: `/tmp/dq-quick-seats-{1280,360}.png`.

### Archive and temporary suspension — 3 December 2026

User-authorized revision: configuration zones/tables accept an optional boolean `archived` (default false), returned explicitly by GET. Archive is a reversible, versioned layout edit using the existing scoped PUT/CSRF/Origin/locking/audit path. No DELETE or identity reuse. Archived zones hide their child tables from the working floor; archived tables are excluded individually. Show archived reveals them in setup and Restore returns them after Save. Unsaved new rows still use Remove.

Temporary zone Active / table In service settings keep configured connections and service preferences across Save/reload. Migration 0013 adds archive flags and a nullable configured_in_service preference: legacy/tools rows fall back to operational status until configured. Operational status remains authoritative for allocation; paused/archived inventory becomes OUT_OF_SERVICE, while restoration resumes only items whose saved service preference was enabled. Independently archived/paused children remain so. Paused graph edges are retained as approved configuration, but unavailable members never qualify for matching. New/re-approved edges still require usable endpoints in an active zone.

Archive, pause or restore never changes HELD/OCCUPIED/DIRTY/CLEANING states. Busy tables/claims prevent archiving or disabling the containing zone; the server checks under the floor lock and rejects atomically. Existing history/labels, full-snapshot checks and stale-layout handling remain. Limits still count archived identities.

UI: explicit confirmation for Archive, draft edits only until Save; Show archived defaults off. Selected-table capacity editing remains available beside the map. Older deactivation text above describes the earlier retirement semantics and is superseded by this revision. Migration is additive and must run explicitly before deploying the updated API.

### Public display daily-number identity — 3 December 2026

Bug-fix contract: each called/waiting public entry now includes `serviceDate` as the stored restaurant-local `YYYY-MM-DD` date, in addition to ticketCode/status. Ticket numbers remain daily numbers; entry identity for display validation and rendering is `(serviceDate,ticketCode)`. Show the date beside each code, including the current call, so an unfinished previous-date ticket is not discarded or confused with a newer one. Reject duplicate identities on the same service date and malformed/missing dates. Preserve current ordering and terminal-state exclusion. No private UUID, customer identity, clock timestamp or new authorization is exposed; the explicitly public date is the only new field. No database migration, rollover cleanup or queue-selection change is needed.

### Host cancellation of WAITING tickets — 3 December 2026

User-authorized extension: POST `/host/queues/{queueId}/entries/{entryId}/cancel` with exactly `{reasonCode}` (`CUSTOMER_LEFT`, `CUSTOMER_REQUEST`, `QUEUE_CLEANUP`). Require HOST, queue grant, Origin/CSRF, strict bounded JSON and scoped entry. Applies to Ready/Not ready, MANUAL/SEATING and open/closed queues. Session inactivity never cancels a ticket.

Use queue → entry locks and recheck grants; only WAITING without an active seating lifecycle becomes CANCELLED. Persist cancelled_at/by/reason and one HOST_CANCEL audit event atomically. No table changes or deletion. Called/seated/terminal/repeated attempts return409; missing/foreign entry in an authorized queue returns404. Races with calling/holding/customer cancellation have one valid outcome; audit errors roll back. Customer/public views retain existing terminal behavior and expose no actor/reason. Host operations history may show the enumerated reason; actor remains internal audit data.

UI: per-WAITING Cancel ticket action, ticket-specific confirmation, required reason, Confirm cancellation / Keep ticket; suspend/refetch live reads around writes. No bulk delete or automatic idle cleanup. Complete/No-show are unchanged. Explicit additive migration0014 precedes the API update and preserves existing customer-cancellation history.

### Public display date visibility follow-up — 3 December 2026

The user requested hiding Service date on the public board. Dates remain in the API and `(serviceDate,ticketCode)` identity for correct daily-number handling, but are no longer rendered beside ticket codes. This supersedes the visible-date requirement above.

### Reviewed UI failure recovery and announcements — 3 December 2026

Host cancellation returns an explicit UI outcome. A confirmed rejection retains the reason and displays the error inside the confirmation dialog; success closes it. A network timeout has an unknown outcome: disable another confirmation in that dialog, refresh the board and ask the Host to close/review before a new attempt. Never automatically resubmit.

Floor configuration GET/PUT requests have a ten-second client deadline. A lost/invalid successful response preserves the draft and blocks further saving and activation until the saved configuration is checked. An explicit check loads a comparison without overwriting the draft; loading the saved version is an explicit user choice. Do not automatically reapply new-resource drafts after an unknown save because the original request may already have created them.

Public display announcements use a separate, concise polite live region for called-ticket or availability changes. Waiting-only changes and unchanged polls do not mutate that announcement. The visual waiting board remains readable outside the atomic live region.
