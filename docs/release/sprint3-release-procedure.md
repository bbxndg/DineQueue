# Sprint 3 release procedure (candidate `sprint3-staging` → `main`)

Prepared 1 December 2026 (ICT) for Sprint 3 Feat 7 / F-13 / G04. This is a procedure and a draft, **not a record of a release**. Nothing here has been merged, deployed or run against the demo Cloud Run service or Cloud SQL. The last deployed release is `main` @ `9131b0a` (Customer ticket history), [Deploy demo run 46042838656](https://github.com/bbxndg/DineQueue/actions/runs/46042838656).

## 1. What the release contains

Candidate: `sprint3-staging` @ `d960f3f90dd3c24692cd1a9389042b23aa9202d9` plus the Feat 7 test/documentation branch once reviewed. Since `9131b0a` it adds:

| Feature | PR | Schema |
|---|---|---|
| F-10 additional queues, F-17 customer status/position (Feat 3) | #70 | — |
| F-11 staff history, F-18 operations analytics (Feat 4) | #71 | `0008_operations_reporting.sql` |
| F-19 floor setup and web seating activation (Feat 5) | #72 | `0009_floor_configuration.sql`, `0010_seating_member_table_index.sql` |
| F-12 public now-serving display (Feat 6) | #78 | `0011_queue_display_settings.sql`, `0012_queue_display_audit.sql` |

All migrations are forward-only and additive (new tables, indexes, a backfilled label column and triggers). 0001–0007 are unchanged. No migration enables seating, grants configuration rights or enables a public display: after deployment every queue keeps its mode, nobody holds a configuration grant and every display is off.

## 2. Release PR (draft text)

> **release(sprint3): floor setup, operations reporting, additional queues, public display**
>
> Merges `sprint3-staging` @ `<final SHA>` into `main`. Contents: PRs #70, #71, #72, #78 and the Feat 7 regression/accessibility/release documentation. Migrations 0008–0012 run once through the existing `dinequeue-migrate` job before the new revision takes traffic.
>
> Local evidence (not deployed acceptance): `docs/testing/sprint3-quality-release-results.md`, including Go race/integration, web unit/lint/type/build, the full production-built browser suite, G02 local load (20 readers, p95 well under 1 s) and G03 at 360/1280 px.
>
> Required before merge: green `CI Docker` on this PR's head SHA (the first CI run for the Sprint 3 features, because PRs into `sprint3-staging` have no CI), and teammate approval.
>
> After merge: the `Deploy demo` workflow builds three images, verifies digests, executes migrations and deploys. Record the run URL, ready revision, API/web/db-tools digests and the smoke output in the results file (G04). Then run the manual checklist in `docs/release/sprint3-release-procedure.md` §4.
>
> No production queue is switched to SEATING, no configuration grant is created and no public display is enabled by this release.

Opening that PR and requesting review are not done here; they need explicit team authorization.

## 3. Migration and deployment steps (existing pipeline)

1. **Before merging:** confirm Cloud SQL automated backups are on (configured by `deploy/first_deploy.py` with a 03:00 window) and note the latest backup time. For extra safety, take an on-demand backup through the console or `gcloud sql backups create` (operator decision; not run here).
2. **Merge the reviewed release PR into `main`.** `Deploy demo` runs: `CI Docker` → build and push images → verify digests → update and execute the `dinequeue-migrate` Cloud Run job with the new db-tools image (`--args=migrate`, `--wait`; a failure aborts before traffic moves) → deploy the service → `deploy/smoke_test.py` → job summary with source SHA, ready revision and three digests.
3. **Migration behavior:** the migrate command applies 0008–0012 in one transaction under an advisory lock and records checksums. Index builds (0010, and 0007 earlier) are plain `CREATE INDEX`, which briefly blocks writes to the indexed table; at demo data size this is seconds. API startup never migrates, provisions, grants or activates.
4. **Do not** run `seed`, `provision-demo`, `provision-floor`, `enable-seating` or `grant-floor-configuration` as part of the release. Each is a separate operator action that needs its own authorization and its exact `--confirm-database`, plus `--i-understand-production` where it applies.

## 4. Public smoke checklist (G04, after deployment)

Use only authorized synthetic accounts on the demo service. Record each result with time, revision and evidence location (outside the repository).

| # | Check | Expected |
|---|---|---|
| 1 | Workflow summary | Source SHA = merged release SHA; ready revision and three digests recorded; automated smoke passed |
| 2 | Automated by `deploy/smoke_test.py`: `/api/health/live`, `/api/health/ready`, `/login`; anonymous `/api/v1/auth/me` and Host `/api/v1/host/queues`; reserved display slug `smoke-check-display-off` | 200 ok, 200 ready, login HTML, both 401 `UNAUTHENTICATED`, display 404 without call data |
| 3 | Customer sign-in → join → Ready → My Ticket shows code and position → Ticket history | Works; history lists only own terminal tickets |
| 4 | Host sign-in → Call next → Complete (MANUAL queue) | Customer sees CALLED then COMPLETED without reload |
| 5 | Host Operations history and analytics for today | Loads; counts include the smoke ticket; no customer identity shown |
| 6 | Floor setup page as an ordinary Host | No setup link; API 403 (no grant was created) |
| 7 | `GET /api/v1/public/displays/<another-slug>/now-serving` (the reserved slug is already automated in #2) | 404 (every display off by default) |
| 8 | Foreign ticket detail as another Customer | 404 |
| 9 | Same-database restart: deploy the same image again (or let a new revision start), then reload My Ticket, history and Host board | Same tickets and states; nothing reset |
| 10 | Optional, only with explicit authorization: grant configuration to a synthetic Host via a one-off db-tools job, enable a display for a synthetic queue, verify the public page, then disable it | Public page shows only CALLED codes; disabling returns 404 |

Do not run load tests, destructive tests or database resets against the public service.

## 5. Rollback and forward-fix

- **Application rollback:** `Deploy demo` → *Run workflow* with `image_tag` = a previous full SHA (for example `9131b0a…`) reuses those images and **skips migrations**. The schema stays at 0012.
- **Compatibility with older binaries:** the 0008–0012 changes are additive. An older binary ignores the new tables, and the 0009 label trigger fills `table_code_snapshot` on its member inserts. So `9131b0a` can run on the new schema, but floor setup, reports and displays are unavailable until roll-forward, and enabled displays return 404. Do not roll back to a binary older than Sprint 2 (`602cd50`), because it does not understand the seating lifecycle states.
- **Never** edit or delete an applied migration or drop new tables to "undo" a release. Fix forward with a new numbered migration and a reviewed code change, released through the same pipeline.
- **If the migrate job fails:** the transaction rolls back, the job fails and traffic stays on the previous revision. Inspect the job logs (no secrets are printed), fix forward and rerun the workflow.
- **If only the new revision misbehaves after a successful migration:** roll the application back as above, then fix forward.
- **Data restore** from a Cloud SQL backup is a last resort for data damage, not for a failed release, and needs an explicit operator decision because it discards later writes.

## 6. Known open items for this release

- The public-read limiter keys on the connecting IP. Behind the Next.js rewrite all browsers share one budget (about ten kiosks); the login limiter has the same property. A trusted-proxy decision is open (DEC-047).
- G04 deployed smoke and the same-database restart on Cloud Run are **NOT RUN** until an authorized deployment of the candidate exists.
