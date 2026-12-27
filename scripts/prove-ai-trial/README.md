# Prove input discovery trial

This open development trial measures whether model suggestions find four deliberately difficult synthetic bugs and retain one straightforward detection. Every bug has an equivalent refactor of the same base as a noise control. The examples were selected with knowledge of the default generator. Results cannot estimate performance on real projects or substitute for an independent evaluation.

Use Git, Python 3.9+, Node 24 and Go 1.22.2+ on PATH. From the ci-kit root, build the revision and run the offline baseline.

```sh
go build -o /tmp/ci-kit-trial ./cmd/ci-kit
python3 -B scripts/prove-ai-trial/run.py --binary /tmp/ci-kit-trial
```

The script creates ten disposable Git repositories and runs `prove --trust --json` on the invented commits only. It reuses the local [development trial](../prove-trial/) fixture helpers. No credentials, input corpus or provider are needed.

## Optional live comparison

Only run this command if you authorize sending the synthetic code and comparison context to Vercel AI Gateway and incurring provider charges. Set `AI_GATEWAY_API_KEY` in the environment beforehand.

```sh
python3 -B scripts/prove-ai-trial/run.py --binary /tmp/ci-kit-trial --live
```

Alternatively, use a trusted, authenticated Claude CLI with tools disabled. This sends the same invented snippets to Claude.

```sh
python3 -B scripts/prove-ai-trial/run.py --binary /tmp/ci-kit-trial --live claude-cli
```

Each baseline is followed by an AI run on the same commits. Baseline and replay invocations inherit only `PATH`. The live arm also receives the selected provider’s environment. The script supplies no chosen calls or answers. Results may vary between runs.

## Compare direct selection with fx

With Vercel’s `fx` on PATH and authorization to use Claude CLI, run the original five pairs twice. Keep the same round limit and compare the JSON rows by name and kind.

```sh
python3 -B scripts/prove-ai-trial/run.py --binary /tmp/ci-kit-trial --live claude-cli --ai-rounds 3
python3 -B scripts/prove-ai-trial/run.py --binary /tmp/ci-kit-trial --live claude-cli --agent fx --ai-rounds 3
```

The default limit is two rounds per project. Direct selection accepts 1–3 rounds and fx accepts 1–6. Both `--agent` and `--ai-rounds` require `--live`.

Use `--extended` for a separate corpus of two bugs and two controls. The JavaScript case needs several calls that build up a balance. The Python case needs a date and bytes in the same record. These cases never enter the original counts.

```sh
python3 -B scripts/prove-ai-trial/run.py --binary /tmp/ci-kit-trial --extended
python3 -B scripts/prove-ai-trial/run.py --binary /tmp/ci-kit-trial --extended --live claude-cli --agent fx --ai-rounds 3
```

## Reading the JSON

- A bug counts as **reproduced** when the input satisfies its case predicate, the target returns true before and false after, and a fresh offline replay gives the exact same input and results. The token is passed as data. Other changes and failed replays are counted separately.
- `corpus` identifies the case set. Live reports include `agent` (`null` for direct selection) and `ai_rounds` for the configured limit. See `ai.selection.rounds` for the actual attempts.
- **Missed** bugs and **clean** controls require an unchanged report with usable comparisons. Any change on a control is **noisy**. Incomplete runs are **inconclusive**. This includes live runs without completed model selection and a compared AI input. Check `ai_status` and each row’s `ai.selection` for skipped rounds or provider failures.
- **Gained** lists baseline misses reproduced by an AI input. **Lost** lists baseline detections missed in the completed live comparison. Each case counts once regardless of the number of witnesses.
- Wall times in milliseconds include CLI confirmation and any model requests. They exclude fixture setup and independent replay. The second run may benefit from warmed caches.

A successful script exit means a report was produced. Check the counts and per-case status before drawing conclusions.
