# Public display waiting list — local verification

1 December 2026, uncommitted changes on `fix/sprint3-localhost-ui-compatibility` over `5a0673b`.

Added a public WAITING list in join order, a prominent latest call and secondary rendering for any additional calls. The existing database still enforces one CALLED entry per queue. Seated/completed and other terminal entries are excluded. Public API fields remain code/status only, with both arrays read in one SQL snapshot. Waiting order is explicitly not a guaranteed calling order.

Verification: web unit runner, lint, typecheck and production build passed. Playwright exercised the actual localhost page with intercepted API fixtures: latest/other calls, waiting order, 1280/360px overflow, empty transition and failure clearing. This is UI fixture coverage, not an end-to-end multi-call lifecycle result. Screenshots: `/tmp/dq-public-display-{1280,360}.png`. The existing DB-backed browser spec was updated for the new DTO and waiting-to-called transition but was not executed in this task.

Backend: `go test -buildvcs=false -tags integration ./internal/queue -run TestF12 -count=1` uses per-test disposable schemas in the localhost `_test` database. Coverage includes waiting order, waiting-to-called transition, completion/no-show removal, settings permissions and exact public key/privacy allowlists. Results are recorded after the run below.

Local API was rebuilt without resetting data; an anonymous read of the enabled `dinequeue-demo` display returned `{"tickets":[],"waiting":[]}`. No production deployment or production verification is claimed.

Final backend result: all seven `TestF12*` integration tests passed (exit 0, package 3.799s), including populated waiting-array privacy checks. The first new fixture attempt incorrectly simulated two CALLED rows and hit the existing unique index; it was corrected to test the supported complete → call-next transition without changing that invariant. Logs: `/tmp/dq-display-{go,browser,build}.log`.
