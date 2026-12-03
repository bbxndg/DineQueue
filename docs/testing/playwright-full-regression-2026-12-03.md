# Complete Playwright regression — 3 December 2026 ICT

Result: **73 passed, 0 failed, 0 skipped**, 7.2 minutes, exit 0, one worker and zero retries.

Tested the current uncommitted worktree on `fix/sprint3-localhost-ui-compatibility` over `8a3ca8e`, including floor capacity editing, persisted pause/Archive/Restore and the public display cross-date ticket identity fix. This is a local production-build check, not a deployment, main release or independent UAT result.

Built fresh API/web/migration/seed production images from this checkout, then migrated, seeded and provisioned an isolated database. The test app used localhost:3109 in Compose project `dinequeue-ci-s3-allcheck-1`, with its own PostgreSQL volume and synthetic accounts. Original localhost:3000, accounts and floor were not used as fixtures. S2 and S3 API restart settings were supplied, so persistence/restart tests executed rather than skipped.

The full suite exercised authentication, login limits, authorization/own-ticket privacy, readiness/position, manual queue operations, matching, atomic hold/seat/no-show/cancel, checkout/cleaning, history, reports, public display lifecycle/polling/restart, cross-date reused ticket numbers, floor setup/Archive/Restore/capacity/dragging, stale/error recovery, keyboard/focus and mobile/desktop layouts. Both the previously obsolete floor assertion and the new public rollover regression passed in this single complete run.

Command: `node --env-file="$DINEQUEUE_BROWSER_ENV" node_modules/@playwright/test/cli.js test --config apps/web/playwright.config.ts`. Environment was generated using `scripts/ci/prepare-env.mjs`; no cloud or developer credentials were used. Logs: `/tmp/dq-playwright-final.log`, `/tmp/dq-playwright-final-{build,start,seed,floor,cleanup}.log`.

After completion, only the test project's containers/volume were removed. The user's original floor still had GI (1), Main (27), Private (2), Terrace (3), total 33 tables. No commit, push or cloud deployment was performed. Passing this suite does not establish that every possible untested scenario is defect-free.
