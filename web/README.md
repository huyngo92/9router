# ONEhub Proxy web console

Single-page console for ONEhub Proxy, built with Vite + React + TypeScript and plain CSS (no UI framework).
The production build is written to `../internal/onehubui/dist` and embedded into the Go binary with `go:embed`,
so it is served by the proxy itself at `/ui/`.

## Develop

```bash
npm install
npm run dev            # http://localhost:5173/ui/, proxies /v8, /v1 and /healthz to the server
ONEHUB_SERVER=http://127.0.0.1:18317 npm run dev   # point at another server
```

## Build

```bash
npm run build          # type-checks, then writes ../internal/onehubui/dist
cd .. && make build    # rebuild the binary so it embeds the new assets
```

Commit the generated `internal/onehubui/dist` so the server can be built without Node.js.

## Layout

| File | Purpose |
| --- | --- |
| `src/api.ts` | Management API v8 client (`/v8/management/...`) and typed helpers |
| `src/ui.tsx` | Shared components: cards, modal, toasts, copy button, `useLoad` hook |
| `src/App.tsx` | Login gate, sidebar and hash-based routing |
| `src/pages/*` | One file per page |
| `src/styles.css` | Design tokens (light and dark) and all styles |

The management key is kept in `localStorage` (or `sessionStorage` when "remember" is unchecked) and sent as
`Authorization: Bearer <key>`.
