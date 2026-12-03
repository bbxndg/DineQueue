# Host waiting-ticket cancellation verification

Date: 3 December 2026 (Asia/Bangkok). Uncommitted follow-up on `fix/sprint3-localhost-ui-compatibility` after `bbc1f53`.

## Scope

The queue Host can explicitly cancel a WAITING ticket after choosing CUSTOMER_LEFT, CUSTOMER_REQUEST or QUEUE_CLEANUP. This works for Ready/Not ready, MANUAL/SEATING and queues closed to new joins. Session expiry does not cancel tickets. CALLED/HELD uses No-show. Cancellation preserves the ticket and records the authenticated actor, time and reason atomically. The protected operations history displays the reason; Customer/public responses do not expose audit actor or reason.

## Executed verification

| Check | Result | Evidence |
|---|---|---|
| Fail-first HTTP integration | Endpoint returned 404 before implementation | `/tmp/dq-host-cancel-red.log` |
| Go vet and complete integration/race suite | PASS, all packages; queue package 192.884s | `/tmp/dq-host-cancel-full-go.log`; `go vet -tags integration ./...`; `go test -buildvcs=false -race -tags integration ./... -count=1` |
| Final migration regression | PASS | `/tmp/dq-host-cancel-final-db.log`; `go test -buildvcs=false -race -tags integration ./db -count=1` |
| Web units, lint, typecheck | PASS, 55 unit tests | Node 22.23.4; `npm test && npm run lint && npm run typecheck`; `/tmp/dq-host-cancel-final-web.log` |
| Final cancellation browser checks | PASS, 3/3, including 10-second stalled-request recovery | `/tmp/dq-host-cancel-final-browser.log` |
| Related browser regression | PASS, 24/24 | Auth, cancel/no-show, Host cancel, My Ticket, operations report, queue operations, readiness and Sprint 1 review; `/tmp/dq-host-cancel-browser-regression.log` |

The backend cases cover permission/CSRF failures, strict reason parsing, scoped 404, terminal/CALLED refusal, repeat cancellation, audit-insert rollback and races against Call Next/Call & Hold. Browser cases cover confirmation, Keep ticket, required reason, mobile width, Host and Customer history, expired Customer session and cancellation timeout recovery.

The first timeout assertion matched both the application error and Next.js route announcer. The locator was narrowed to the application message before rerunning. This was a test locator failure; the timeout message was present.

## Environment and boundaries

Browser tests ran against production-built images on an isolated local Compose project, with synthetic accounts and disposable test data. Go integration tests used disposable schemas; the full suite used `dinequeue_cancel_regression_test`. No public deployment or production test is claimed. The complete historical browser suite was not rerun for this follow-up.

Localhost received additive migration 0014 and rebuilt API/web. HTTP health checks returned 200 and the original local floor retained 33 tables. No existing customer ticket was cancelled by this verification. No teammate approval, commit or push is claimed.
