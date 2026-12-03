# Full local audit — 3 December 2026 ICT

Tested branch: `fix/sprint3-localhost-ui-compatibility`, HEAD `8a3ca8e` plus current uncommitted capacity/Archive/pause changes. This is a worktree verification, not a committed-release, cloud, independent-UAT or deployment result.

## Results

| Check | Actual result |
|---|---|
| Go formatting and `go vet -tags integration ./...` | Passed |
| `go test -race -json -tags integration -count=1 ./...` | Passed: 160 top-level tests, 243 including subtests. Nine tested packages passed; two packages have no test files. No test failures/skips. |
| Web unit tests on Node 22.23.4 | 52 passed, 0 failed/skipped |
| Web lint and typecheck | Passed, including a final check after the browser assertion update |
| Production Docker builds: API, web, migrate, seed | Passed; explicit migration/seed/provision and startup readiness passed |
| Initial Playwright suite against production images | 71 passed, 1 failed of 72, 7.4 minutes; no skipped tests |
| Floor browser suite after assertion maintenance | All 4 passed, including the previously failed case, 20.9 seconds. A subsequent complete run including the rollover fix passed all 73 cases; see the next row. |
| Final complete Playwright rerun after fixes | 73 passed, 0 failed/skipped, 7.2 minutes; [complete result](playwright-full-regression-2026-12-03.md) |
| Offline deployment stub tests | 36 passed |
| Offline release/build/smoke unit tests | 79 passed |
| CI configuration isolation tests | 7 passed |
| Additional real API outage/recovery browser scenario | Passed: protected page shows recovery UI without raw internal details; Try again recovers after restart |
| Additional cross-service-date public display scenario | Confirmed during audit; fixed in the subsequent rollover regression, below |

The full browser run exercised login/logout, rate-limit feedback, own-ticket/RBAC privacy, queue issuance/readiness/position, manual calls/completion, matching and stale preview, Call & Hold/seat/no-show/cancel, checkout/cleaning, persistence/restart, history/pagination/filtering, reporting, public display enablement/polling, floor setup/version/busy checks, Archive/Restore, quick capacity editing, keyboard/focus and 360/1280px layouts. Restart environment variables were supplied for both S2 and S3, so restart cases were executed rather than skipped.

## Product defect found and subsequently fixed: public display fails on reused ticket codes across dates

Reproduced using a new synthetic restaurant/queue and separate customers in the isolated browser database:

1. Leave an active WAITING entry from the previous restaurant-local service date with sequence 1.
2. Create a WAITING entry on the next service date, also with sequence 1, in the same queue.
3. Enable the public display and open its page anonymously.

API returns HTTP 200 with `{"tickets":[],"waiting":[{"ticketCode":"X-001","status":"WAITING"},{"ticketCode":"X-001","status":"WAITING"}]}`. The display shows “Display unavailable. Trying again shortly.” instead of its waiting list.

Daily ticket-number reuse is valid in the database. `NowServing` currently includes active rows across service dates without a date discriminator. `parseNowServing` rejects repeated ticket codes across its lists. Together these make a valid cross-date snapshot look malformed. Public-only code/status fields also leave reused codes ambiguous to viewers. A coordinated domain/API/UI decision is needed for outstanding tickets across dates (for example, an explicit displayed service-date grouping, or a documented current-service-date boundary with handling of previous-day calls). Simply removing the duplicate check does not resolve ambiguous numbers. The subsequent fix adds the explicitly public serviceDate to each code/status and uses `(serviceDate,ticketCode)` for validation/render identity, preserving old tickets and showing dates visibly. The targeted follow-up passed; see [rollover fix results](public-display-rollover-fix-results.md).

Evidence: `/tmp/dq-allcheck/public-rollover.log`, `/tmp/dq-allcheck/public-rollover-defect.png`. Scenario data was deleted afterward.

## Resolved test maintenance issue

`apps/web/e2e/floor.spec.ts` still required the removed “Approved connections” text and the old “None” text. It failed before reaching its selection and mobile assertions. Updated it to verify the exact approved pairs returned by the scoped floor API and the rendered SVG lines (two for Terrace, zero for Private). The pair selection, keyboard toggle, list/map and responsive checks remain enabled and all four floor tests passed on rerun. This was an obsolete assertion, not a floor runtime failure.

## Environment and boundaries

Used newly generated synthetic credentials/configuration, a dedicated PostgreSQL container with an empty database for Go tests, and a separate Compose project `dinequeue-ci-s3-allcheck-1` with web at `localhost:3109`. Browser fixtures used `dinequeue_browser_test`; the real user's app at port 3000 and its database/account/floor were not used for test fixtures or restarts. The extra API-outage case stopped only `dq-s2-allcheck-api`. All test-owned containers/volumes were removed after verification; original containers remained running.

Logs are under `/tmp/dq-allcheck/`: `go-tests.jsonl`, `go-stderr.log`, `web-checks.log`, `images.log`, `browser-full.log`, `floor-rerun.log`, `api-outage.log`, `public-rollover.log`, `deploy-stub.log`, `release-tests.log`, `ci-tests.log`, `final-static.log`. Do not interpret a passing existing suite as proof that no untested edge cases remain: the cross-date scenario above originally failed outside that suite and now has explicit regression coverage.
