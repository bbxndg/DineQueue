# Sprint 3 Feat 3 — Additional queue and Customer position

Combined F-10/F-17 implementation on `feat3/sprint3-queues-customer-status`, based on `e6d391632c0766e966ba714b62c20a96ee6c6d22`. Verification date 30 November 2026 ICT. Results apply to the uncommitted working tree. Contract source is #55, S3-AC-05/06 and STS Q01–Q03/U01–U03.

## Implementation

- `cmd/db provision-queue` validates fixed queue/restaurant/Host UUIDs, a trimmed name, uppercase prefix, exact connected database and explicit production consent. A restaurant row lock serializes provisioning. Repeating the same identity preserves ticket counters, tickets and grants. A requested explicit Host grant is inserted idempotently. Conflicting names/prefixes or an incompatible existing queue are refused atomically. New queues start MANUAL.
- Existing authenticated queue selectors and join/Host endpoints serve the extra queue. Queue-local daily numbering remains independent. Existing shared-floor locking coordinates both queues.
- Owned active/detail/history DTOs add `position`, `positionReason`, `estimate` and `observedAt`. The SQL statement reads the ticket and its eligible-order count from one snapshot. Ready MANUAL WAITING entries count earlier Ready WAITING entries in the same queue and service date by `(joined_at,id)`.
- Null-position precedence is terminal/CALLED → NOT_WAITING, WAITING SEATING → TABLE_DEPENDENT, remaining Not ready → NOT_READY. ETA returns `{available:false,minutes:null,reason:INSUFFICIENT_DATA}`. Customer cards explain these states through the existing refresh coordinator.

## Local checks

- Initial `TestCustomerPositionReasons` attempt failed to compile because the new DTO fields did not exist. This is API-contract build RED, rather than a behavioral assertion failure. The test passes after implementation.
- The first full Go run found the old F-03 exact DTO count of 11. Its expectation now permits exactly 15 fields and retains the private-field rejection assertions.
- An intermediate race test used an undefined error constant, then an incorrect expected error. The corrected assertion requires `TABLE_NOT_AVAILABLE` for the losing cross-queue hold and verifies one HELD assignment and exactly two HELD tables.
- One intermediate regression run shared the browser database after migrations. The foundation test requires an empty public schema, so final Go regression uses a separate `dinequeue_feat3_regression_test` database.
- New browser workflow passed 1/1 against the production-built web app and a local API connected to disposable PostgreSQL. It covers Not ready, rank 2 → 1 through polling, two owned queue cards, independent B-001 numbering, Host denial, SEATING explanation and logout.
- Additional browser batch passed 10 cases, skipped H12 because no restart script was configured, and failed readiness because the earlier My Ticket case left a seed user's active ticket. Removing that test-only ticket and rerunning readiness passed 1/1. Logs retain both attempts.
- Web unit tests, lint, typecheck and production build passed. The first sandboxed Next.js build could not parse its TypeScript subprocess output. The permitted build outside that sandbox completed successfully.

Final Go integration/race suite and `go vet -tags=integration ./...` completed with exit 0. The verbose log contains 120 top-level PASS and 75 passing subtests, zero failures and zero skips. `TestS3PositionSnapshotBoundaries` covers UUID ties and service-day isolation. The three targeted position/provision/race tests also passed three consecutive race-enabled runs.

The real CLI `provision-queue` command completed twice against the disposable database with the same queue identity. Browser verification used a production-built Next.js app on localhost:3013. The API ran locally with development origin configuration. No public deployment check was performed in this task.

Logs are outside the repository at `/tmp/dq-s3-feat3-*.log`. Important records are `final-go`, `targeted-final`, `browser`, `browser-regression`, `readiness-retest`, `web-tests`, `lint`, `typecheck` and `build`.

## Review verification

The review amendments use commit `99c6bf071f189bf37406d7c820aa434dfae91e8d` as the pre-fix baseline. They remain in the working tree for the author to commit.

Required provisioning arguments are now checked before configuration loading and database access. Queue-specific flags are registered only for `provision-queue`. The CLI tests initially failed because missing arguments and irrelevant flags reached configuration loading, then passed after the parser change. A fully specified CLI provisioning command also completed against the disposable browser database.

Owned active/detail reads now require and validate the four status fields on both initial server reads and client refreshes. READY_ORDER requires a positive safe integer and Ready WAITING state. Other reasons require null position and their corresponding readiness/status. The estimate remains explicitly unavailable and the observed timestamp must be an ISO UTC instant. The regression tests also ran against an exported copy of the original reader from `99c6bf0`, where malformed responses were accepted. The corrected reader rejects them and the coordinator retains the previous snapshot with an invalid-response failure.

Real PostgreSQL concurrent provisioning tests passed three consecutive race-enabled runs. Identical requests converge on one queue/grant, while different IDs requesting the same prefix produce one success and one configuration refusal. Every run verifies preserved existing ticket rows, counters and grants, with no partial new queue/grant.

The final Go integration/race suite passed 123 top-level tests and 83 subtests with zero failures and skips. `go vet -tags=integration ./...` passed. The web unit suite passed 34 tests including subtests. Lint, typecheck and production build passed. Browser verification against the built web app passed 9 cases with one H12 restart skip because the restart script was unset. The new case checks malformed-position stale state and successful recovery on both the list and detail pages. Logs are in `/tmp/dq-s3-review-*.log`, including the original-reader reproduction and current green results.

## Operator setup

From `apps/api`, with the intended private environment loaded and migrations already applied, provide the actual restaurant and Host IDs. This example uses the existing synthetic demo identities.

```sh
go run -buildvcs=false ./cmd/db provision-queue \
  --queue-id=10000000-0000-4000-8000-000000000002 \
  --restaurant-id=30000000-0000-4000-8000-000000000001 \
  --name='Second counter' --prefix=B \
  --host-id=20000000-0000-4000-8000-000000000003 \
  --confirm-database='<exact-database-name>'
```

Production additionally requires `--i-understand-production`. Repeating the same setup must preserve existing data. A separate explicit seating activation follows the existing guarded command when SEATING mode is required.

## Issue draft and review

Issue creation through the connected GitHub integration returned HTTP 403, `Resource not accessible by integration`. No Issue number was assigned.

Suggested title: `[Sprint 3 - Feat 3] Additional queue and Customer queue position`.

Scope and acceptance for the Issue are AC05–06 and Q01–Q03/U01–U03 above. Link this verification record and the existing #55 contract. Teammate review, committed-SHA verification, sprint3-staging integration and a deployed feature check remain release work.
