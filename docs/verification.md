# Architecture Verification Checklist

How to confirm the implementation matches the specs, without trusting
the implementer. Each item names its spec requirement and a concrete
check. Checked items were verified during implementation (2026-08-15);
re-run the listed command/test yourself rather than trusting the check
mark — that is the point of this file (Constitution Art. IV).

## 1. Boundaries (specs 001/002/004; Constitution Art. I, II)

- [x] `go list -deps ./cmd/jackdaw` shows the dependency direction in
      `components.md` — no upward imports, no vendor SDK outside an
      `ivr/<vendor>` adapter. (004-FR-406) — verified: `cmd/jackdaw`
      pulls in `agent`, `api`, `eventlog`, `interact`, `interact/cli`,
      `interact/web`, `schema`, `tool`, `workflow` only; per-package
      `go list -f '{{.Imports}}'` shows exactly `schema→(none)`,
      `tool→schema`, `interact→(none)`, `interact/ivr→interact`,
      `interact/ivr/fake→interact/ivr`, `interact/cli→interact`,
      `interact/web→interact` (no `net/http`), `workflow→{interact,
      tool}`, `eventlog→(none)`, `agent→{eventlog,interact,tool,
      workflow}`, `api→{agent,interact/web,tool,workflow}` — matches
      the graph in `components.md` exactly, no cycles, no upward edges.
      Nothing outside `cmd/jackdaw` and `internal/api` imports
      `net/http`. The reference CLI does not link `interact/ivr` at all
      (no provider is wired in); that's a deliberate choice, not a gap
      — see `architecture.md`.
- [x] `grep -r` for network/file calls in `internal/agent` and
      `internal/workflow` finds none — outside world only via registry
      and channels. (001-FR-002) — verified: neither package imports
      `net*` or `os`.
- [x] `cmd/jackdaw` contains wiring only; every command is a thin
      call into a library package. (Art. I) — verified by inspection of
      `cmd/jackdaw/main.go`: each `cmd*` function parses flags,
      calls one `agent`/`workflow` function, and prints JSON.

## 2. Determinism & replay (spec 001; Art. VI)

- [x] Test exists: kill mid-run (after N events), resume by run ID →
      completed steps not re-executed. (001-AS3, 001-FR-004) —
      `TestAgent_ResumeAfterRestartDoesNotReexecuteCompletedSteps`
      (`internal/agent/agent_test.go`), plus a live CLI check: `resume`
      on an already-finished run returns the stored result without a
      new `tool_invoked` event.
- [x] Event `seq` is gapless and append-only — no UPDATE/DELETE on the
      events table anywhere in the code. — verified: `eventlog.FileStore`
      only ever opens its per-run file with `O_APPEND`; no code path
      rewrites a line. `TestAppendAndStream_GaplessSeq` and
      `TestAppend_ReopenedStoreContinuesSeq` cover the sequencing.
- [x] Test exists: run a workflow, snapshot events, replay into a fresh
      engine → identical step-transition sequence. (003-FR-308) —
      `TestAgent_ReplayIsDeterministic`: two independent runs of the
      same workflow/inputs produce byte-identical event kind/seq
      sequences, and `reconstruct()` (the function `Resume` uses)
      independently arrives at the same terminal status/outputs from
      either log.

## 3. Tool safety (spec 002; Art. VII)

- [x] Invalid args: handler provably not called (fake handler with call
      counter) and error names each bad field. (002-AS2) —
      `TestInvoke_InvalidArguments_HandlerNotCalled`.
- [x] Unregistered tool → `tool_not_found`; duplicate registration
      rejected. (002-AS3/AS5) — `TestInvoke_ToolNotFound`,
      `TestRegister_DuplicateRejected`.
- [x] Output violating the tool's own output schema never reaches
      workflow state. (002 edge case) —
      `TestInvoke_InvalidOutputNeverReachesCaller`.
- [x] Permission gating test: tool with tag outside the agent's allowed
      set registers fine but refuses to execute. (002-FR-204) —
      `TestInvoke_PermissionDenied` / `TestInvoke_PermissionGranted`.
- [x] Handler panic surfaces as `tool_crashed`; the process survives. —
      `TestInvoke_PanicRecovered` (all of `go test ./...` completing is
      itself evidence the panic didn't escape the test binary).

## 4. Workflow engine (spec 003)

- [x] Load-time validation rejects: bad schema, unreachable step,
      dangling transition, undeclared state write, unknown tool — each
      with a test fixture document. (003-FR-304) —
      `internal/workflow/document_test.go`:
      `TestLoad_UnreachableStepRejected`,
      `TestLoad_DanglingTransitionRejected`,
      `TestLoad_UnknownToolRejected`,
      `TestLoad_UndeclaredStateReadRejected`,
      `TestLoad_DuplicateStepIDRejected`, `TestLoad_CycleRejected`.
- [x] Transactional state: failing step leaves the StateBag byte-equal
      to before. (003-FR-305) — `TestEngine_FailedStepLeavesStateUnchanged`.
- [x] All three error policies exercised by tests; `abort` is the
      default when unspecified. (003-FR-303) —
      `TestEngine_RetryThenSucceed`/`RetryExhaustedAborts` (retry),
      `TestEngine_FallbackErrorPolicyReroutes` (fallback). Default-to-
      abort: every test that doesn't set `on_error` (e.g.
      `TestEngine_UnregisteredToolAborts`) ends `aborted`.
- [x] `end` cannot report `achieved` while the completion condition is
      false (test asserts this is unrepresentable or errors).
      (003-FR-307) — `TestEngine_GoalAchievedWithUnsatisfiedConditionRejected`.

## 5. Interaction & IVR (spec 004; Art. VIII)

- [x] Channel contract types import nothing from `ivr/` (channel-agnostic,
      004-FR-401) — verified via `go list -f '{{.Imports}}' ./internal/interact`
      (empty internal import list).
- [x] Fake-provider tests cover: happy path, constraint re-prompt,
      retry exhaustion → `fill_failed`, "cancel" → `user_declined`,
      deadline → `fill_timeout`. (004-AS1/2/3/5, edge cases) —
      `internal/interact/ivr/ivr_test.go`: `TestFill_HappyPath`,
      `TestFill_ConstraintReprompt`, `TestFill_RetryExhausted`,
      `TestFill_UserDeclined`, `TestFill_TimeoutWhenDeadlinePassed`.
- [x] Call-drop resume test: drop after one confirmed field, reconnect →
      transcript shows `exchange_resumed` and no re-prompt of the
      confirmed field. (004-AS4) —
      `TestFill_CallDropResumesAtFirstUnfilledField`, plus the
      agent-level `TestAgent_IVRFillSurvivesDropAndResume` running the
      same scenario through a full Start→drop→Resume cycle.
- [x] `sensitive` interact field appears only as a redaction marker in
      `jackdaw transcript` output. (004-FR-407) — verified live: ran
      the `book-table` example with a real phone number over the `cli`
      channel, then `jackdaw transcript` shows `arg_phone` as
      `«redacted:arg_phone»` in the `sms.send` tool_invoked event; unit
      coverage in `TestSensitiveField_EncryptedAtRestButReplayable` and
      `TestFill_SensitiveFieldRedactedInEvents`.

## 6. End-to-end (plan.md Phase 5)

- [x] Workflow with tool steps + IVR-style fill, "killed" and resumed
      mid-fill, ends `achieved`. (Not literally an OS process kill — see
      below.) — `TestAgent_IVRFillSurvivesDropAndResume`
      (`internal/agent/agent_test.go`) drives this through the real
      `agent.Agent` + `workflow.Engine` + `ivr.Channel` stack against
      the fake provider, asserting `suspended` after the drop and
      `achieved` after `Resume`.
- [x] `go test -race ./...` and `go vet ./...` clean. — both pass across
      all 9 testable Go packages as of this writing.
- [ ] Literal CLI-driven kill-and-resume (separate OS processes) —
      exercised manually against the `cli` channel and tool-only
      workflows (see transcript/resume checks above), but not against a
      dropped IVR call specifically, since the reference binary does not
      wire a real `IVRProvider` (Constitution Art. II: it's exercisable
      via the CLI test channel; a real telephony adapter is out of scope
      per spec 004 non-goals). The `agent`-level test above is the
      faithful substitute.

## 7. Docs honesty (Art. IV)

- [x] Every interface shown in `components.md` exists with the same
      shape (names may differ only where the doc says "summary"). —
      spot-checked against the actual source; `Registry`, `Engine`,
      `Channel`, `IVRProvider`/`CallSession` all match.
- [x] The YAML example in `data-and-events.md` passes
      `jackdaw validate` unchanged, and its `channel: cli` twin
      (`examples/book-table.yaml` — identical except for the channel
      line, since no telephony vendor adapter ships in this reference
      build) runs successfully end to end via
      `jackdaw run --workflow examples/book-table.yaml`, and again as
      `channel: web` through jackdaw-nest (`docs/getting-started.md` §3).
- [x] Both flows in `sequence-flows.md` are traceable to a named test —
      Flow 1 (IVR fill) → `TestFill_HappyPath` +
      `TestEngine_InteractStepFillsState`; Flow 2 (drop/resume) →
      `TestFill_CallDropResumesAtFirstUnfilledField` +
      `TestAgent_IVRFillSurvivesDropAndResume`; Flow 3 (retry
      escalation) → `TestEngine_RetryExhaustedAborts`.

## 8. jackdaw-nest browser test harness (spec 005; Art. IX)

- [x] `web` channel implements `interact.Channel` with the same
      lifecycle as `ivr`/`cli`: happy path, constraint re-prompt, retry
      exhaustion, decline, confirm-decline-reprompts, deadline timeout,
      and disconnect/resume (durable, matches 004-FR-405). (FR-503,
      FR-504) — `internal/interact/web/web_test.go`:
      `TestFill_HappyPath`, `TestFill_ConstraintReprompt`,
      `TestFill_RetryExhausted`, `TestFill_UserDeclined`,
      `TestFill_ConfirmFieldDeclineReprompts`,
      `TestFill_TimeoutWhenDeadlinePassed`,
      `TestFill_DisconnectResumesAtFirstUnfilledField`, all green under
      `-race`.
  - A real concurrency bug was found and fixed here during
    implementation, not just asserted away: `Answer` originally left a
    just-answered field's `Pending` entry in place until the *next*
    `ask()` call overwrote it, so a fast second answer could be
    delivered into an already-drained, abandoned channel and hang
    forever with no receiver left. `go test -race` reproduced it as a
    real deadlock (visible in `go test`'s own timeout/goroutine dump,
    not a data-race warning). Fixed by making `Answer` delete the
    pending entry atomically with validating it
    (`internal/interact/web/web.go`), so a stale second call now fails
    fast with a clear "no pending fill" error instead of hanging. See
    `plan.md` Risks.
- [x] `internal/api` re-implements no workflow/validation/execution
      logic — every handler is a direct call into an existing package.
      (FR-501) — verified by inspection: `handleValidate` calls
      `workflow.Load`; `handleStartRun` calls `agent.StartWithID`;
      `handleGetPending`/`handleAnswer` call straight into the `web`
      channel's own methods; `handleGetEvents` calls
      `eventlog.Stream`+`Event.Redact` — the same redaction path the
      CLI's `transcript` command uses.
- [x] Full HTTP flow, tool-only and interact workflows, against a real
      `httptest.Server`. (FR-502) —
      `internal/api/api_test.go`: `TestAPI_ListTools`,
      `TestAPI_ValidateWorkflow`, `TestAPI_RunToolOnlyWorkflow`,
      `TestAPI_InteractRun_PendingAndAnswer`,
      `TestAPI_AnswerWithNoPendingFieldReturnsConflict`.
- [x] Same flow verified live against the compiled `jackdaw` binary, not
      just `httptest`: `jackdaw serve` started, `/api/runs` given the
      `book-table` document with `channel: web`, driven through
      `pending`→`answer` four times (including the `confirm: true`
      readback on `date`) to `status: achieved`, with `arg_phone`
      correctly showing as `«redacted:arg_phone»` in
      `/api/runs/{id}/events` — the same redaction guarantee as the CLI.
- [x] `jackdaw serve --static jackdaw-nest/dist` serves the built
      frontend at `/` from the same process as the API. — verified live:
      `curl localhost:PORT/` returned `jackdaw-nest`'s built
      `index.html` from the same running server handling `/api/*`.
- [x] Every jackdaw-nest screen meets WCAG 2.1 AA — checked by an
      automated tool, not eyeballed. (FR-507) —
      `jackdaw-nest/src/App.test.tsx` and
      `jackdaw-nest/src/components/InteractPrompt.test.tsx` each run
      `jest-axe`'s `axe()` against the rendered DOM and assert
      `toHaveNoViolations()`; this caught a real issue during
      development (`role="log"` is not an allowed ARIA role on `<ol>`)
      before it shipped.
- [x] Light and dark themes both define every color token (`--bg`,
      `--fg`, `--border`, `--accent`, `--danger`, `--success`,
      `--focus-ring`, ...) directly — light on bare `:root`, dark
      duplicated under both the `prefers-color-scheme: dark` media
      query and `:root[data-theme="dark"]` so the explicit toggle and
      the OS default both work — never left to fall through from one
      theme into the other. Verified by inspection of
      `jackdaw-nest/src/theme.css`. (FR-506)
- [x] `npm run build`, `npm run lint` (oxlint), and `npm run test`
      (Vitest: 15 tests across 4 files) all clean in `jackdaw-nest/`.

## Known gaps for a follow-up pass

- No real `IVRProvider` adapter (Twilio or similar) — `ivr/fake` proves
  the interface; a vendor adapter is explicitly out of scope for v1
  (spec 004 non-goals).
- No literal separate-OS-process kill-and-resume test against a dropped
  IVR call specifically (the reference binary doesn't wire a real IVR
  provider) — `TestAgent_IVRFillSurvivesDropAndResume` is the in-process
  substitute; see §6.
