# jackdaw-nest

Browser test harness for the [jackdaw](../README.md) agent (spec
[005](../specs/spec-005-test-harness-ui.md)). Write or paste a workflow
document, drive it field by field, watch the event transcript fill in
live, and export the whole session as one artifact file.

This app owns no workflow logic itself — validating, executing, and
field-validating a workflow all happen server-side, in the same
`internal/agent`/`internal/workflow`/`internal/tool` packages the CLI
uses, over the HTTP API `jackdaw serve` exposes (`internal/api`). See
`../docs/architecture.md` and `../docs/getting-started.md`.

## Development

```sh
# terminal 1, from the repo root — the API this app talks to
go run ./cmd/jackdaw serve

# terminal 2, from this directory — the dev server proxies /api to :8080
npm install
npm run dev
```

## Scripts

- `npm run dev` — Vite dev server with hot reload (proxies `/api` to `localhost:8080`)
- `npm run build` — type-check (`tsc -b`) and produce `dist/`
- `npm run test` — Vitest (component tests + an automated accessibility
  check via `jest-axe` on every screen, per Constitution Art. IX)
- `npm run lint` — oxlint
- `npm run preview` — serve the production build locally

`jackdaw serve --static jackdaw-nest/dist` serves this app's production
build directly from the `jackdaw` binary, so a single process can run
the whole harness without a separate frontend server.
