# jev-lint

Use [`ci-kit lint`](lint.md) for new integrations. It supports local rules, Jev and other decision providers, with `--explain` for coverage and `--offline` to disable model calls.

Existing `ci-kit jev-lint` callers retain the original `jev_*` JSON fields. See the [migration guide](lint.md#migration) for credential binding, configuration and output changes, or the [legacy action](../actions/jev-lint/README.md) for its inputs.

```bash
ci-kit schema jev-lint
ci-kit jev-lint --json --offline --base origin/main
```
