# Public display daily-number rollover fix — 3 December 2026 ICT

Uncommitted worktree on `fix/sprint3-localhost-ui-compatibility` over `8a3ca8e`. This follows the defect reproduced during the full local audit; it does not claim a release or cloud verification.

## Fix

The public snapshot now carries the stored restaurant-local `serviceDate` for each code/status. The frontend validates the exact three-field allowlist and uses `(serviceDate,ticketCode)` to identify rows across both called/waiting lists. Different dates may reuse a daily number; the same identity still cannot appear twice. Impossible/missing/noncanonical dates are rejected. UI renders each date as the stored date string, including the current call, rather than converting it through a browser timezone. React list keys use the composite identity.

Outstanding old tickets remain visible, and queue selection/order/terminal transitions remain unchanged. The only extra public field is a date: no private UUID, customer identity or clock timestamp is exposed. No database migration or rollover deletion was added. The API and frontend should be updated together.

## Verification

- RED: the new `daily ticket numbers may repeat across service dates` reader case failed against the old parser; `TestF12PublicDisplayDistinguishesDailyNumbers` failed against the old API because both codes lacked a date. Logs: `/tmp/dq-rollover-red.log`, `/tmp/dq-rollover-go-red.log`.
- GREEN: all 8 `TestF12*` Go integration tests passed with `-race`, including exact key/privacy allowlists, cross-date code identity, waiting order, settings permissions and lifecycle removal (8.702 seconds). Tests used disposable schemas.
- Web unit suite on Node 22.23.4: 54 passed, 0 failed/skipped. The six reader tests include both cross-date list combinations, duplicate same-date identity and malformed calendar dates. Lint/typecheck passed.
- Production Docker builds (API, web, migrate and seed) passed.
- All four public-display Playwright tests passed against the isolated production-built app (1.3 minutes): enablement/permissions, lifecycle/polling/read failure, real API restart persistence, and cross-date reused numbers in both CALLED/WAITING and WAITING/WAITING combinations. The rollover case also checks 360px and 1280px overflow. Restart cases were enabled, not skipped.

Logs: `/tmp/dq-rollover-{go-green,web-checks,images,browser}.log`. A subsequent single complete Playwright run on the same application worktree passed all 73 tests (0 failed/skipped, 7.2 minutes), including this fix; see [complete regression](playwright-full-regression-2026-12-03.md).

The localhost development API was rebuilt after verification of the targeted rules; the web container could reach it (401 without a session, as expected). No schema or existing floor/ticket data was reset. The separate browser test project and its volumes were removed after verification. No commit/push or production deployment was performed.
