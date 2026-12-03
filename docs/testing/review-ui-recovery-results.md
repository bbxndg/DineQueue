# Reviewed UI recovery and announcement verification

3 December 2026, Asia/Bangkok. Uncommitted changes after `256a0ef` on `fix/sprint3-localhost-ui-compatibility`.

## Changes

| Area | Behavior |
|---|---|
| Host cancellation | Explicit outcome reaches the dialog. Definite errors retain the reason and show an inline error; successful requests close it. Unknown network outcomes block resubmission in that dialog and require closing/reviewing the refreshed queue. A committed cancellation disappears after refresh without another POST. |
| Floor save | GET/PUT use ten-second deadlines. Unknown save outcomes release busy state, retain the draft, block save/activation and offer Check saved layout. Comparing does not overwrite edits. The user explicitly loads the saved version before continuing; automatic replay/reapplication of potentially created resources is prevented. |
| Public display | Only meaningful call/availability changes update a concise polite live region. The visual Waiting list sits outside the atomic live region. |

## Executed checks

- Web units: 55/55 passed (`/tmp/dq-review-fixes-static.log`).
- Lint and typecheck passed; web production image build passed (`/tmp/dq-review-fixes-build.log`).
- Browser regression: 15/15 passed in 2.0 minutes across `floor-setup.spec.ts`, `host-cancel.spec.ts` and `public-display.spec.ts` (`/tmp/dq-review-fixes-browser.log`). Includes stalled requests, lost committed responses, retry after rejection, stale layout reconciliation, restart persistence and existing activation checks.
- Additional Host Call/Complete browser regression: 2/2 passed in 3.0 seconds (`/tmp/dq-review-fixes-host-regression.log`). Final lint/typecheck passed (`/tmp/dq-review-fixes-final-static.log`).
- Announcement assertions observe DOM mutations: waiting-only updates and unchanged polls do not modify the announcement; calling a ticket does. Actual screen-reader speech was not manually tested.

Tests ran against isolated production-built localhost images and disposable synthetic fixtures, not the user's active restaurant/tickets. No production deployment, full backend rerun, teammate approval, commit or push is claimed for this follow-up.
