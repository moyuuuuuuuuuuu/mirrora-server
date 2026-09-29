# Storage layout

- Persistent user uploads and generated results: `BOS_USER_PREFIX/{yyyy}/{mm}/...`
- Versioned frontend assets: `BOS_STATIC_PREFIX/{release}/...`
- Local storage is development-only; production startup rejects an incomplete BOS configuration.

After building the client, upload immutable assets with:

```bash
go run ./cmd/syncstatic ../client/dist/build/h5 2026-09-29.1
```

AK and SK are server-only environment values. Never expose them through uni-app variables or commit them to Git.
