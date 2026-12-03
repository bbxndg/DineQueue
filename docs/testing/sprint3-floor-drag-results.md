# Floor setup visual dragging — local verification

Date: 1 December 2026 ICT. Branch: `fix/sprint3-localhost-ui-compatibility`; uncommitted working-tree changes. This record covers frontend visual editing, not a production release.

Floor setup now provides a zone map with Pointer Events dragging, pointer capture, touch support, optional 5% snapping, arrow keys (Shift = 10 units), cancellation and 0–100 bounds. Moving changes the draft only; Save changes uses the same atomic Save layout API. Add table here uses the currently selected zone. Edit table details focuses the existing form; manual coordinates remain in Advanced position. No automatic connections or new permissions were introduced.

Final production-build browser run: **15/15 PASS** in 40.4 seconds across `accessibility.spec.ts`, `floor-setup.spec.ts` and `local-compatibility.spec.ts`. New cases verify no PUT during dragging, Escape restoring the pre-drag draft, keyboard changes, explicit save/reload persistence, bounds, a CDP-dispatched touch drag, selected-zone additions and unchanged approved connections. Existing busy/stale/permission checks and keyboard/mobile coverage passed. The keyboard audit now includes native summary controls and excludes controls inside closed details; setup assertions scope existing save notices separately from the new movement announcements. This is targeted coverage, not a new full-suite claim.

Lint, typecheck and production build passed. Test environment: Chrome, web `http://localhost:3107`, current API image `dinequeue-sprint2-api`, disposable `dinequeue_drag_test` database. Local visual inspection of the existing 27-table localhost floor used selection/detail navigation only, without saving changes to user data.

Commands: `npm run lint`; `npm run typecheck`; `API_INTERNAL_URL=http://127.0.0.1:18087 npm run build`; `npm --workspace apps/web run test:e2e -- local-compatibility.spec.ts floor-setup.spec.ts accessibility.spec.ts` with isolated DB credentials, Chrome channel and task-local restart/psql wrappers.

Evidence outside the repository: `/tmp/dq-drag-final-browser.log`, `/tmp/dq-drag-build.log`, `/tmp/dq-drag-lint.log`, `/tmp/dq-drag-types.log`; `/tmp/dq-visual-floor-editor.png` (existing localhost, no saved edits), `/tmp/dq-drag-mobile.png` (isolated fixture).

No commit or push was performed. No backend schema, migration or runtime business rule changed for this work.
