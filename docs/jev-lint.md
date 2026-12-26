# jev-lint

See [actions/jev-lint/README.md](../actions/jev-lint/README.md).

Local:

```bash
ci-kit jev-lint --base origin/main
ci-kit jev-lint --json --base origin/main
ci-kit schema jev-lint
```

Direct TypeSafe: `TYPESAFE_API_KEY` or `JEV_API_KEY`.

Vercel AI Gateway: `AI_GATEWAY_API_KEY`. Optional `--provider vercel --zero-data-retention`.

Custom: `--provider custom --base-url URL --api-key-env VAR`.

Repository config cannot set `jev.base_url` except the canonical TypeSafe default. Pass `--base-url` or `JEV_BASE_URL` for Gateway, custom, or local endpoints.
