# Record trusted Python calls

Use this optional helper when a script or test already exercises a changed function with representative inputs. It requires Python 3.9+ on POSIX and uses only the standard library.

**Run only trusted code with sanitized inputs.** The script or module runs with your full local permissions and environment. Arguments and defaults are saved in plain text without redaction. Reports and replay commands can also disclose them. Keep the output outside the repository in a private directory and delete it when finished.

From the root of a trusted project, select one top-level function and a script that calls it. Set `RECORDER` to your local copy.

```sh
RECORDER=/path/to/ci-kit/scripts/prove-record/record.py
private=$(mktemp -d)
python3 "$RECORDER" --target src/pricing.py:quote \
  --output "$private/calls.jsonl" tests/example.py
```

To run a module instead, pass `--module` before its name. Arguments after the name go to the module.

```sh
python3 "$RECORDER" --target src/pricing.py:quote \
  --output "$private/test-calls.jsonl" --module pytest -q tests/test_pricing.py
```

Check the count on stderr. The recorder creates a new file with mode 0600 and refuses existing files or symlinks. It preserves the command's exit status. A failed run can leave partial data. An empty file means no usable calls were captured.

To compare recorded inputs on two trusted committed revisions, choose the actual PR base and head.

```sh
ci-kit prove --trust --base origin/main --head HEAD \
  --inputs "$private/calls.jsonl" --recorded-only --json
```

Omit `--recorded-only` to include generated probes.

## Coverage

- The profiler observes one synchronous, undecorated, module-level Python function on the current thread. It ignores methods, generators, async functions and unrelated functions with the same name. Avoid other tools that replace `sys.setprofile`.
- Each JSONL row contains `path`, `function`, `args` and `kwargs`. It captures bound values at entry, before mutations. Positional parameters include applied defaults and positional-or-keyword values. Keyword-only parameters and extra keywords go in `kwargs`. The profiler cannot recover which defaults were omitted. Use a hand-written call to test a changed default.
- Only JSON scalar values, lists and string-keyed dictionaries are supported. Replay assumes object key order is irrelevant. The recorder skips tuples, subclasses, nonfinite numbers, deeply nested values, cycles and shared mutable objects. It captures neither global state nor prior calls needed to reproduce a stateful execution.
- Each row fits within 4 KiB excluding the newline. Capture stops after 96 distinct rows by default. Set `--limit` between 1 and 1024 before the script or module name.

Run the self-contained synthetic tests with `python3 scripts/prove-record/test_record.py` from the ci-kit checkout.
