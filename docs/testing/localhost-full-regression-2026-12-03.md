# Local full regression — 3 December 2026

Branch: `fix/sprint3-localhost-ui-compatibility`, uncommitted workspace after `bbc1f53`. This run includes Host WAITING cancellation, local API readiness ordering and hiding service dates on Public display. No commit, push, cloud deployment or teammate approval is claimed.

| Check | Observed result | Command / evidence |
|---|---|---|
| Go formatting | PASS | `test -z "$(gofmt -l .)"` |
| Go vet | PASS | `go vet -tags integration ./...` |
| All Go integration/race tests | PASS, 257 tests/subtests, 9 packages; 2 packages have no tests | `go test -race -json -tags integration -count=1 ./...`; `/tmp/dq-allcheck/go-tests.jsonl`, `/tmp/dq-allcheck/go-stderr.log` |
| Web units | PASS, 55/55 | `npm test`; `/tmp/dq-whole-web.log` |
| Web lint and types | PASS | `npm run lint && npm run typecheck`; Node 22.23.4 |
| Current web production build | PASS | `/tmp/dq-public-ui-build.log`; reused unchanged application source for the full browser run |
| Complete Playwright suite | PASS, 76/76, 7.6 minutes, no retries | `node --env-file=<isolated browser.env> node_modules/@playwright/test/cli.js test --config apps/web/playwright.config.ts`; `/tmp/dq-whole-browser.log` |
| CI environment helpers | PASS, 7 tests | `python3 -m unittest discover scripts/ci/tests`; `/tmp/dq-whole-ci-tests.log` |
| Deployment helper unit tests | PASS, 79 tests | `python3 -m unittest discover -s deploy/tests -p 'test_*.py'`; `/tmp/dq-whole-deploy-tests.log`; mocked service calls, not a real deployment |

Browser coverage includes login/logout and access control, join/duplicate/privacy, readiness and queue position, Host manual operations, matching and stale previews, group hold/seat/no-show/checkout/cleaning, floor layout editing and Archive/Restore, Customer history, Host history/analytics, Public display, polling/network/access-loss recovery, API restart persistence, responsive and keyboard cases, and Host cancellation with reason/history/timeout recovery.

## Environment and discarded attempt

Go used a disposable PostgreSQL container `dq-allcheck-go-db`. Playwright used a separate Compose project `dinequeue-ci-s3-allcheck-1` on localhost:3109, synthetic accounts and `dinequeue_browser_test`. Existing localhost:3000 customer tickets and floor were not test fixtures.

The initial browser attempt omitted `provision-floor`, so a Terrace selection case timed out. That attempt was stopped, its log retained in `/tmp/dq-whole-browser-discarded-missing-floor.log`, and the isolated database recreated. The reported 76/76 result is from the clean rerun after seed and floor provisioning, not a retry hiding a failed application case.

These results cover automated local regression on this workspace. They do not guarantee absence of every defect, constitute human UAT, or verify the deployed public URL.
