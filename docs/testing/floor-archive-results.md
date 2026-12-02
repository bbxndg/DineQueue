# Floor archive and temporary pause — local verification

3 December 2026 ICT. Uncommitted changes over `8a3ca8e` on `fix/sprint3-localhost-ui-compatibility`, including the preceding selected-table seat control improvements. No production deployment or release is claimed.

## Behavior

- Saved tables/zones have Archive and Restore actions. Archive requires confirmation, hides working-floor inventory after Save and retains IDs, configuration and history. Show archived reveals hidden setup rows. Unsaved rows still use Remove.
- Temporary Active / In service changes preserve configured connections and per-table service preference across Save/reload. Effective operational status remains OUT_OF_SERVICE when paused or archived. Restoring a zone does not enable individually archived/paused tables.
- Existing floor locking, versioning, permission, CSRF/Origin, historical-zone and busy-member protection remain. Archive/disable refuses HELD/OCCUPIED/DIRTY/CLEANING and live-claim inventory; accepted edits still record audit/snapshot and invalidate previews.
- Additive migration 0013 initializes archived=false and leaves configured_in_service NULL for legacy rows until configured, preserving operational values. Migration history 0001–0012 is unchanged. Explicit migration precedes API deployment.

## Executed checks

- `go test -buildvcs=false -race -tags integration ./... -count=1`: exit 0 in a disposable empty `dinequeue_archive_regression_test` database. All packages passed, including migration preservation, S1/auth, matching, seating/lifecycle, reporting and F-19. The temporary database was removed after the run.
- The targeted `TestF19` integration suite also passed. New assertions check pause/restore service preferences, Archive/Restore hiding, retained connections/row counts, a fresh-service read, strict archived boolean parsing and busy archive/zone refusal. Existing migration preservation assertions compare all pre-existing fields and explicitly verify initial archive/preference defaults.
- Web unit runner, ESLint, TypeScript and production build passed. The final lint/type/build follow the last UI guard/text changes.
- Playwright ran against localhost web/API with a separate synthetic restaurant/queue and temporary Host session. It checked pause → Save → reload → resume, retaining an independently paused table; table Archive → Save/reload → Show archived → Restore; zone Archive/Restore; busy Archive disabled in UI plus HTTP 409 from API; and selected-table capacity changed to 6 then saved. No page errors or document overflow at 1280px and 360px. Synthetic restaurant/session/grants/config rows were removed; the user's floor was not modified by these browser checks.
- Repository browser regression coverage in `local-compatibility.spec.ts` was extended. The standalone real-API Playwright workflow above was executed; the subsequent full regression passed all 73 browser tests, including the repository Archive/Restore case (see [complete regression](playwright-full-regression-2026-12-03.md)).

Logs: `/tmp/dq-archive-browser.log`, `/tmp/dq-archive-go.log`, `/tmp/dq-archive-full-go-success.log`, `/tmp/dq-archive-{web-test,lint,types,build-final}.log`. Screenshots: `/tmp/dq-archive-{1280,360}.png` (localhost synthetic fixtures).

An initial broad Go run used the existing developer `_test` database and failed the foundation requirement for an empty database. Migration assertions also initially compared newly added columns as if they were old values. The final run used a new empty database and preserved comparisons of every old field plus explicit new-column default assertions. The successful run's exit code was 0; a prior overlapping run shared the raw log path, so its trailing output is excluded from `full-go-success.log`.

Local migration 0013 and the API update were applied without resetting existing data. Production requires the same explicit migration before updating the API; it was not performed here.
