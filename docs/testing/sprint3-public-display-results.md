# Sprint 3 Feat 6 — Public now-serving display (F-12)

Scope: F-12 / FR-019, NFR-010/013/015 / S3-AC-08 / STS P01–P03. Branch `feat6/sprint3-public-display`, created from `sprint3-staging` at `e91917e29c031f6be46…` (Feat 5 floor setup and its configuration grants, PR #72, integrated). Verification date: 1 December 2026, Asia/Bangkok. **All results are for that SHA plus the uncommitted working tree**, not for a committed, reviewed or deployed SHA. No GitHub Issue was created for this feature yet; a draft is kept outside the repository pending the team's decision. No Issue number is claimed.

## Implemented behavior

- **Settings storage.** Migration `0011_queue_display_settings.sql` adds `queue_display_settings` (queue PK, globally unique slug with the contract pattern, `enabled`, `version`, `updated_by/updated_at`). It creates no rows; no row means the display is disabled. Migrations 0001–0010 are unchanged.
- **Protected settings.** `GET` and `PUT /api/v1/host/queues/{queueId}/display-settings` require the queue grant (route middleware and service recheck) and the Feat 5 restaurant configuration grant (`hasConfigurationGrant`). PUT also requires CSRF/Origin, an exact body `{expectedVersion, enabled, slug}` and the current version. In one transaction the write locks the queue row, share-locks the grant row, compares the version and then inserts (version 0 → 1) or updates. Responses: 200 `{enabled, slug, version}`; 400 `VALIDATION_ERROR`; 403; 409 `STALE_SETTINGS` or `DISPLAY_SLUG_TAKEN`. GET is an addition to the contract table so the UI can show the current version (DEC-047).
- **Public read.** `GET /api/v1/public/displays/{slug}/now-serving` has no authentication middleware and keeps the existing 5 s deadline. One statement reads the enabled setting and the queue's CALLED tickets and returns only `{tickets:[{ticketCode,status:"CALLED"}]}`. Unknown and disabled slugs are both 404, malformed or UUID-shaped slugs 400. Responses are `no-store` and set no cookie. There is no route by queue ID.
- **Public page.** `/public/now-serving/{slug}` reads no session and renders no private data. The client polls through the shared Lab 7 coordinator: every 5 s only while visible, one read in flight, obsolete reads aborted on hide or unmount, an immediate read when visible again. Reads are cookie-free (`credentials:'omit'`). Any failure replaces the board with "Display unavailable" (the previous call is cleared). A 404 shows "not available" and keeps polling, so a kiosk recovers when re-enabled.
- **Host UI.** `/host/display?queueId=…` shows the current state and version, a labelled address field, an enable checkbox, Save and Reload, plus clear messages for invalid, duplicate, stale, CSRF and permission errors. A "Public display" link appears on the Restaurant floor page only for configuration-granted Hosts. Next.js proxies only the two new exact API paths.

## Executed checks

Go: `golang:1.26.10-bookworm` container against the isolated `dq_go_test` database (one schema per fixture). Browser: disposable `dq_f5_test` (migrate, seed, `provision-floor`), local API on 127.0.0.1:18087, production `next start` at `http://127.0.0.1:3107`, Node 22.23.4, installed Chrome. Logs are in the session scratch directory on this Windows 11 machine, not in the repository. No public deployment or Cloud SQL was touched; all accounts are synthetic.

| Time (ICT) | Check | Result |
|---|---|---|
| 00:48 | RED 1: `go vet -tags=integration ./internal/queue/` with the new tests only | FAIL as expected: `DisplaySettings undefined` |
| 00:48 | RED 2: compile-only stub, `go test -tags=integration -run TestF12` | FAIL as expected 4/4 (routes absent → 404) |
| 00:49 | GREEN: same, `-race` | 4/4 PASS |
| 00:53 | `playwright test e2e/public-display.spec.ts` | 1/3. **Real defect found:** `/public/now-serving/{queueId}` rendered because a UUID matches the slug character pattern, so a Host could have chosen the queue ID as the slug. Second failure: P03 exceeded the default 30 s test timeout (test budget, not product). |
| 00:55 | Fix: UUID-shaped slugs rejected in settings, the public API and the page; P03 timeout raised; Go and web unit tests extended | Go TestF12 4/4 PASS; web 45/45 |
| 00:56 | Rerun `public-display.spec.ts` after rebuild and DB reset | **3/3 PASS** (restart case executed, not skipped) |
| 00:57 | `go test -race ./...`, `go vet ./...`, `go vet -tags=integration ./...`, `go test -tags=integration -race -count=1 -v ./...` | PASS: 150 top-level / 83 subtests, 0 fail, 0 skip |
| — | `npm test`, `npm run lint`, `npm run typecheck`, `npm run build` (with the test `API_INTERNAL_URL`) | PASS (45 unit tests, 3 new) |
| 01:03–01:10 | Full `npm run test:e2e` after DB reset, API restart and limiter wait | 59 passed / 1 failed: Lab 7 `L7-T-16 losing access…` timed out waiting for the active ticket on `/my-queue` (line 167). That page and its APIs are untouched by this change. |
| 01:11–01:18 | `polling-lifecycle.spec.ts -g "L7-T-16" --repeat-each=8` | 24/24 PASS (the grep matches three cases) |
| 01:19–01:27 | Second full `npm run test:e2e` after a fresh DB reset | 59 passed / 1 failed: a different Lab 7 case, `L7-T-16 network/server failure…`, hit the 30 s **test timeout** (30.0 s) while waiting for `/my-queue` |

The browser RED for the UUID defect is the failing 00:53 run; the browser spec itself was written after the API was GREEN.

## STS mapping

| Case | Coverage |
|---|---|
| P01 | `TestF12PublicDisplayLifecycle`: default off (no row → 404 and `{enabled:false,slug:null,version:0}`), saved-but-disabled 404, enabled exact body, unknown 404, seven malformed slugs 400, stale 409 `STALE_SETTINGS`, duplicate slug on another queue 409 `DISPLAY_SLUG_TAKEN` with no row written, completion and no-show remove the code, disable returns 404, settings read back by a fresh service instance. `TestF12DisplaySettingsConcurrentWriters`: same-version writers → one 200, one 409, one committed version. Browser: default off, UI enable, stale second write 409, settings and public read after a real API restart. |
| P02 | `TestF12PublicResponsesExposeNoPrivateData`: exact key sets for success (`tickets`, `tickets.ticketCode`, `tickets.status`) and errors (`error.code/message/requestId`), with and without a session cookie. Bodies contain no user emails, names, queue/restaurant/entry/user IDs, queue or restaurant names, session token, CSRF token, field names such as `joinedAt`, or dates. No `Set-Cookie`; `no-store`. Queue ID as slug 400; no queue-ID route. `TestF12DisplaySettingsPermissionsAndValidation`: queue-only Host, configuration-only Host and Customer 403, anonymous 401, missing CSRF and foreign Origin 403, eleven invalid bodies (including a UUID slug) 400 with no row, revoked grant 403 while the enabled display stays readable. Browser: rendered page source without IDs, CSRF tokens, queue/restaurant names or emails; ordinary Host sees no link, a refusal message and 403; Customer 403; cookie-free public requests. |
| P03 | Browser: call shows the code without reload; complete clears it; a second call then no-show clears it; hidden → no reads for one interval, visible → immediate read; a held read keeps a single request for over two intervals; a 503 shows "Display unavailable" and clears the code, recovery shows it again; disabling turns the board to "not available" without reload. |

## Remaining

Teammate review, commit, staging integration, CI on a committed SHA, deployment and public deployment smoke are not done. Enabling 0011 on Cloud Run follows the reviewed backup/forward-fix procedure. **The full browser suite was not green in either run (59/1 both times).** The two failures are different Lab 7 `polling-lifecycle.spec.ts` cases that both stalled on the first `/my-queue` load. Those cases normally take 23–24 s of the 30 s per-test budget: 23.0 s and 24.0 s in the Feat 5 review run before this change, 23.5 s and 24.2 s here, then 30.0 s in the timed-out run. They passed 24/24 in isolation. Feat 6 does not touch `/my-queue`, its API or the polling coordinator code, so this is attributed to a pre-existing tight test budget, but it was not checked against a separate baseline build. Not fixed here (out of F-12 scope); it needs an owner, e.g. a larger timeout for those Lab 7 cases.
