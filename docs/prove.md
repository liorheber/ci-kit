# ci-kit prove

Run the same Python, JavaScript, TypeScript, Go or Java call on two commits. Each confirmed change includes the input, both outcomes and a replay command. Prove runs offline unless you [enable model-selected inputs](#model-selected-inputs).

[Try a checkout change](#replay-a-checkout-change) · [Require reviewed calls](#require-reviewed-calls) · [Choose flags](#choose-a-run) · [Read the report](#read-a-result) · [Evaluation and limits](prove-evaluation.md)

## Start with a preview

From the ci-kit checkout, build with Go 1.22.2 or later using `go install ./cmd/ci-kit` and put the installed binary on PATH. The v0.4.0 release predates this command. From the **target repository root**, inspect the files first.

```sh
ci-kit schema prove
ci-kit prove --dry-run --base origin/main --head HEAD --json
```

Use the actual PR base and head SHAs in CI. To compare against a branch's common ancestor, supply `--base "$(git merge-base origin/main HEAD)"`. The command compares the exact commits in the specified order, even when the head is an ancestor of the base. Dirty edits are excluded. Preview lists candidate source files and the old and new line ranges in `edits[]` without loading a runtime. Lines are one-based. A zero count uses Git’s preceding-line anchor for an insertion or deletion.

Inspect `base_project` and `head_project` for manifests, lockfiles and source roots near the edits. Review `base_project.workloads` before passing one value to `--record`. A suggestion means a matching path exists. Prove does not run it during preview. If `truncated` is true, some paths may be missing.

Use the [offline staging helper](../scripts/prove-runtime/README.md#stage-from-a-preview) with a saved preview and reviewed wheels, installed Node packages, an npm cache or a local Go proxy. For a Python workspace with a committed `uv.lock`, [stage its dependencies](../scripts/prove-runtime/README.md#uv-workspaces) from a reviewed wheelhouse with `--uv-lock`. Add `--uv-group test` for the test group. Each revision must satisfy its own lock. A missing dependency can leave a comparison inconclusive.

### Isolation

Importing a module or compiling a package can run arbitrary code. For other people's projects, use a disposable runner without credentials, with a reviewed local Docker runtime image. Preinstall the relevant runtimes and dependencies. The [offline runtime recipe](../scripts/prove-runtime/README.md) stages local wheels, Node packages and pinned Go modules from reviewed inputs. The image must include `sleep` and must contain no credentials. Inspect the image ID before running.

```sh
image=$(docker image inspect --format '{{.Id}}' ci-kit-runtime:local) &&
  ci-kit prove --sandbox "$image" --base origin/main --head HEAD --json
```

`--sandbox` requires a local `sha256:` image ID. Each revision gets a separate container with networking disabled, a read-only snapshot mounted at `/src`, a non-root user, a private writable `/tmp`, resource limits and no host credential mounts. Containers last for the comparison. The tool never pulls an image or falls back to local execution. Use a dedicated disposable VM as the outer boundary for untrusted changes. Do not put secrets in Git, the image, fixtures or results. Git archives honor export attributes. Symlinks and submodules are omitted. Archives are capped at 512 MiB and 100,000 entries per revision.

If dependencies changed, [stage each revision separately](../scripts/prove-runtime/README.md#different-dependencies-on-each-side). Keep the OS and language versions identical unless the PR changes those too.

```sh
ci-kit prove --base "$base" --head "$head" --sandbox "$base_image" --head-sandbox "$head_image" --json
```

`--sandbox` supplies the base and recorder image. The head uses that image unless you set `--head-sandbox`. Check `base_image` and `head_image` in the report. Replay pins both IDs. With different images, either code or dependencies can explain a difference.

`--trust` executes code **with local user permissions**. Use it only for reviewed local examples or inside your own isolated guest. Temporary directories and a restricted environment cannot prevent access to host files or the network. Both revisions share the host toolchain. `--node-modules` explicitly allows both trusted revisions to resolve the checkout's installed Node packages. For sandboxed Node projects put equivalent dependencies in the runtime image at `/node_modules`.

With `--trust`, Prove checks the extracted files after each batch. It removes new files and restores changed or missing files from the pinned commit. If a batch wrote to the snapshot, Prove retries independent calls one at a time. Write retries have their own budget of 96 pairs per batch, 192 per run and three seconds per batch. They leave crash recovery available to other functions. Unchecked inputs appear as `batch_snapshot_write`. A failed reset stops further comparisons. Explicit setup and sequence steps still share state. This check cannot isolate writes outside the snapshots or detect every in-memory side effect.

## Replay a checkout change

[PR Brief](pr-brief.md#follow-the-evidence) found an unchanged test that expects `price(20)` to return `20`. Does the new code still do that?

This Bash example needs Node 24, Git and jq. It creates a temporary repository with two commits. Inspect both versions before running the second block. Use `--trust` only for this self-contained example.

```bash
sample=$(mktemp -d) && cd "$sample" && git init -q || exit 1
git config user.name Checkout
git config user.email checkout@example.invalid
mkdir -p src/checkout .ci
echo 'export function price(total: number) { return total }' > src/checkout/price.ts
echo '{"path":"src/checkout/price.ts","function":"price","args":[20],"expect":{"kind":"return","value":20}}' > .ci/prove.jsonl
git add src/checkout/price.ts .ci/prove.jsonl
git -c commit.gpgsign=false commit -qm 'Charge full price'
cat > src/checkout/price.ts <<'TS'
export function price(total: number) {
  console.log(total)
  return total * 0.9
}
TS
git -c commit.gpgsign=false commit -qam 'Apply loyalty discount'
echo '{"path":"src/checkout/price.ts","function":"price","args":[20]}' > choices.jsonl
ci-kit prove --dry-run --base HEAD^ --head HEAD --chosen choices.jsonl --json
```

Check that `input_checks[0]` shows `name_seen` on both sides. Restrict the comparison to that one call.

```bash
ci-kit prove --trust --base HEAD^ --head HEAD --chosen choices.jsonl \
  --recorded-only --save-contract review.jsonl --json > prove.json || test "$?" = 1
jq '.changes[0] | {input, before, after}' prove.json
jq -r '.changes[0].replay' prove.json
```

Expect exit `1` from Prove. The base returns `20` and the head returns `18`. Neither call identifies the customer. Check whether guests reach this path before approving the discount.

The last line prints a complete `ci-kit prove` command with both commit SHAs and `--replay`. Verify the commits and input, then run that command in the sample repository. It needs neither `choices.jsonl` nor a model. Never pipe report text into a shell.

## Require reviewed calls

The checkout example saves the changed call in `review.jsonl` with its base result. Compare it with the contract committed before the discount.

```bash
cat review.jsonl
ci-kit prove --trust --base HEAD^ --head HEAD --gate .ci/prove.jsonl \
  --recorded-only --json > gate.json || test "$?" = 1
jq '.gate' gate.json
```

Expect `blocked` and exit `1`. The call reproduced each time, so `verified` is `1` even though the price changed. Return to your original repository with `cd -`.

For your project, add `--save-contract review.jsonl` to a comparison, model-assisted run or single replay. Prove writes confirmed changes to a new private file, preserving argument order and each full base outcome. Check `saved_contract` for the count. No changes means no file. If any witness lacks a usable base outcome, has opaque state or exceeds the contract limits, the export fails as a whole. Run without export to inspect the findings and add the flag to one eligible replay. A new API has no base outcome. To protect that API, reverse the commits so the revision with the API runs first.

Omit `--dry-run` and `--save-inputs`.

Choose the behavior to protect. To preserve a fix, use the **fixed commit as base** and the buggy commit as head. Review and sanitize the selected lines. Merge the nonempty JSONL file on the base branch before enabling the [CI check](#github-actions). Prove reads that Git blob even if the PR deletes the file or your checkout replaces it. Use one distinct call per line. Each call can occupy up to 32 KiB, or 64 KiB including the expected result. The entire file must fit in 8 MiB. The per-function input limit also applies.

```jsonl
{"path":"src/checkout/price.ts","function":"price","args":[20],"expect":{"kind":"return","value":20}}
```

Without `expect`, the base call must return normally. To pin its full outcome, include `kind`, `value` and any observed argument mutations in `after`. For an expected Python exception use `"expect":{"kind":"throw","value":"ValueError"}`. Put ordered steps in `setup`. Run sequences and replays separately.

Prove runs each required call alone and repeats it twice in fresh processes on both revisions, even for matching results. Check `gate.blob`, `gate.scope` and `gate.cases[]` for the base file, scope and result by line. Incomplete cases can include a diagnostic `replay`. For `contract_base_mismatch`, compare `expected` with `actual`.

| Gate | Exit | Meaning |
| --- | --- | --- |
| `passed` | 0 | All required calls verified and no differences or incomplete checks in scope. |
| `blocked` | 1 | At least one confirmed difference, even if other checks were incomplete. Inspect `changes[].replay`. |
| `incomplete` | 2 | No confirmed difference, but a call was unstable, the base failed its expectation or evidence was missing. Invalid contracts also exit 2 with an error on stderr. |

Use `--recorded-only` to check the contract and any other supplied calls (`listed_calls`). By default, discovery runs too (`contract+discovery`) and can block the check. A pass covers the calls compared. Edited lines may still be untested. A dry run reports `preview` and verifies no calls.

## Choose a run

Configure Prove with flags and local files. It reads no `.ci-kit.yml` policy. The [starter workflows](../README.md#github-actions) leave execution off.

| Goal | Flags |
| --- | --- |
| Inspect commits | `--base origin/main --head HEAD --dry-run --json`. Use `--cwd` for another checkout. |
| Compare generated calls | Replace `--dry-run` with [`--sandbox IMAGE_ID`](#isolation). Reserve `--trust` for reviewed local code. |
| Try agent suggestions offline | [`--proposals suggestions.jsonl`](#try-agent-suggestions-offline) skips inputs that throw on the base. |
| Select calls | [`--chosen` or `--inputs`](#record-and-choose-inputs) for JSONL, [`--record`](#record-a-committed-workload) for a base workload. Add `--recorded-only` to omit generated calls. |
| Require reviewed calls | [`--save-contract review.jsonl`](#require-reviewed-calls) exports changed calls for review. `--gate .ci/prove.jsonl` reads the contract from the base commit. |
| Preserve state | [`--sequence`](#stateful-calls) for ordered calls or `setup` inside one JSONL entry. |
| Bound the run | `--max-inputs 2048` per function and `--timeout 110s` by default. `--include-rejected` includes generated calls that throw on the base. |
| Reuse evidence | [`--save-inputs`](#supply-or-reuse-a-corpus) writes a new private file. [`--pr-body`](#read-a-result) checks for mentions. `--replay` repeats one call. |
| Resolve dependencies | [`--go-import` or `--resolve-js`](#opt-in-project-layouts). `--node-modules` requires trusted local execution. |
| Reach more branches | `--explore` combines arguments from successful calls. Python and JavaScript also use edited line hits. |
| Find a shorter replay | `--minimize` tries fewer setup steps and smaller arguments. |
| Request model inputs | [`--ai`, `--llm`, `--model` and `--ai-rounds`](#model-selected-inputs) require permission to share source and execute proposals. |
| Investigate a missed change | [`--ai --agent fx`](#investigate-with-fx) can inspect possible callers, try setup steps and revise inputs after each comparison. |

### Explore and shorten calls

```sh
ci-kit prove --sandbox "$image" --base "$base" --head "$head" \
  --inputs calls.jsonl --explore --minimize --json > report.json
```

`--explore` starts with up to four successful examples per function when no edited line hits are available. For JavaScript, TypeScript, Go and Java it swaps one string, number or boolean at a time between calls of equal length. Both calls must have the same kind of value at that position. Python also combines keyword arguments, tries nearby values and prioritizes calls that reached new lines. Further rounds require new line hits in Python or plain JavaScript.

Run exploration after collecting examples. It skips typed and stateful calls and targets with confirmed differences. It adds at most 128 generated calls in three rounds within the input and time limits. See `exploration` for attempts, comparisons and changes.

`--minimize` tries up to 24 shorter variants across the report within eight seconds or one third of the remaining time, whichever is shorter. Each successful variant reproduces both original outcomes twice. Use `reductions[].change_index` to find the original in `changes[]`. The smaller input and replay are separate from saved calls. The search may miss shorter inputs.

Both flags run offline. Omit them for previews, sequences, recorded-only runs and replay.

## Record and choose inputs

Use sanitized calls captured by a test harness, literal examples or inputs chosen by an agent. Each line of `calls.jsonl` names a repository-relative source path, function, positional argument array and optional Python keyword arguments.

```jsonl
{"path":"pricing.py","function":"shipping","args":[50]}
{"path":"inventory.js","function":"available","args":[1]}
{"path":"limits.ts","function":"canRetry","args":[3]}
{"path":"discount.go","function":"Discount","args":[10]}
```

### Try agent suggestions offline

A coding agent can propose boundary cases without sharing code with another provider. Save plain calls like the examples above in a private JSONL file. Preview the targets first.

```sh
ci-kit prove --base "$BASE" --head "$HEAD_SHA" --proposals suggestions.jsonl --dry-run --json
ci-kit prove --base "$BASE" --head "$HEAD_SHA" --proposals suggestions.jsonl --sandbox "$image" --json
```

Use `--proposals` for guesses. Each line accepts `path`, `function`, `args` and optional Python `kwargs`, up to 4 KiB. Sensitive-looking values, setup, typed fixtures and source labels are rejected. This flag makes no provider request. It cannot be combined with `--sequence` or `--replay`.

Check `proposals_loaded` for nonblank input lines before deduplication, `sources.proposed` for usable comparisons and `skipped[]` for `base_rejected`. If the base raises an exception, the suggestion is skipped by default. If every suggestion is rejected and no other calls compare, the result is inconclusive. A return on base and an exception on head still count as a difference.

Use `--chosen` for reviewed examples, including invalid inputs when an error is part of the contract. Explicit calls and base test examples take precedence over duplicate suggestions. When you supply suggestions, Prove runs recorded and chosen calls in a separate process so a failed suggestion cannot discard their results. Add `--include-rejected` to check error behavior on all generated and proposed inputs.

### Model-selected inputs

Use this only when you have permission to share the edited code and run model-selected arguments. Start with the offline preview. Use a trusted host to contact your selected provider and a disposable isolated environment for the code under test. Keep provider credentials out of both runtimes. Never expose them to an untrusted PR workflow.

```sh
ci-kit prove --base "$BASE" --head "$HEAD_SHA" --sandbox "$image" \
  --ai --llm vercel --ai-rounds 2 --timeout 110s --json > report.json
```

| Selection | Model and access |
| --- | --- |
| `--ai` or `--ai --llm vercel` | Amazon Ergo via Vercel AI Gateway, `amazon/ergo-1.0`, using `AI_GATEWAY_API_KEY` |
| `--ai --llm openai` | `gpt-5.4-mini` using `OPENAI_API_KEY` |
| `--ai --llm anthropic` | `claude-sonnet-4-6` using `ANTHROPIC_API_KEY` |
| `--ai --llm claude-cli` | Trusted authenticated Claude CLI on PATH, using its default model. Requires support for safe mode, disabled tools and disabled session persistence. Local authentication and managed settings still apply. |

Use `--model` to override the selected provider's model. No fallback provider is used. Requests can incur charges. The executable for `claude-cli` runs on the host in a fresh directory. The project runs separately. With `--trust`, even a valid argument could cause the project to access files or make network requests. Use that mode only for code and environments safe for arbitrary inputs.

The first request follows the offline comparisons. Review both revisions before enabling selection. Filters can miss sensitive data and worked examples.

| Request data | Limits |
| --- | --- |
| Source from both commits, marked edits and paths | Up to eight files, four hunks per file and 32 KiB of initial source, including earlier guards and loops when available. Prove filters large, generated, test-like and potentially sensitive files. |
| Functions, counts and edited Python or JavaScript lines reached | 64 KiB for the whole request. Later requests can pair each earlier proposal with its status (same, changed, base rejected or unconfirmed) and up to 16 observed edit lines per side. Missing line numbers can mean tracing was unavailable. |
| Recordings, test inputs, PR text, return values and error messages | Excluded from the request. |

Each round accepts up to 12 proposals with plain JSON arguments and Python keyword arguments. Prove can try up to 24 more calls with locally inferred Python setup or Go writer constructors. Use a reviewed `--chosen` file for explicit setup, typed objects and follow-up operations. All proposals follow the usual input cap, base rejection filter and replay checks. Only observed results determine findings.

Set `--ai-rounds` from one to three, or up to six [with fx](#investigate-with-fx). Both default to two. Each request has at most 25 seconds or half the remaining budget, whichever is shorter. Omit `--ai` for dry runs, replay, sequences and recorded-only runs.

| Field | What to check |
| --- | --- |
| `ai.status` | `complete` means at least one new call was compared. No eligible targets, no new comparisons or a provider failure prevents a clean pass. Missing credentials cause a configuration error. |
| `ai.eligible_targets`, `ai.exercised_targets` | How many eligible functions received a comparison. See `coverage[].ai_compared` per function. Missing counts mean zero. |
| `ai.rounds[]` | Proposal counts, exclusions, accepted calls, local variants (`configured`), comparisons, changes and timings. |
| `sources.ai` | Total model-assisted comparisons, including local variants. |

[Run the synthetic comparison](../scripts/prove-ai-trial/README.md) to check the setup.

### Investigate with fx

Use [Vercel fx](https://github.com/vercel-labs/fx) when a call needs setup or a guard prevents it from reaching the edit. For example, if an empty cart skips the discount, fx can inspect how callers populate the cart, then try an earlier `add` call before checking the total.

Install a trusted `fx` binary on the host PATH. We tested v0.0.21. Configure the [input provider](#model-selected-inputs) on that host. No fx login is needed. For `--llm claude-cli` with fx, install a CLI version that supports `--json-schema`. Prove accepts only the structured action from that response. Keep credentials out of the project runtime. Only proceed with permission to send filtered source, possible callers and comparison feedback to the provider and run the suggested calls.

```sh
fx --version
ci-kit prove --base "$BASE" --head "$HEAD_SHA" --sandbox "$image" \
  --ai --agent fx --llm vercel --ai-rounds 3 --timeout 110s --json > report.json
```

Prove starts fx with a temporary home and a local HTTP connection on `127.0.0.1`. It passes neither the user profile nor provider keys to fx. The agent requests comparisons through a single MCP tool, `probe`. Prove validates the calls, executes them on both commits and rechecks differences. It delegates no shell commands, repository access or package installation to fx.

- Each round can try up to 12 calls or request context for the next round. A lookup can add up to 4 KiB per edited file within the 64 KiB request limit. Same-file callers and setup signatures are static hints. A caller match alone gives no coverage.
- If a response is malformed, all calls fail validation or the planner stops before comparing anything, Prove can ask for a correction. Each attempt counts toward `--ai-rounds`. Check `ai.rounds[].issue` for the reason. Invalid calls never reach the runtime.
- The selected provider can use skip categories, earlier proposals and observed edit lines to revise the next call. For example, it can change the input shape after `base_rejected`. Return values, error messages and recordings stay local.
- A proposal can include up to four earlier calls to the same function (`prior_args`) or four setup calls to listed targets in the same file (`setup`). Python also accepts `$date`, `$clock`, `$bytes`, `$decimal` and `$iterator` fixtures.

After inspection, fx can use a public setup method on the same Python or JavaScript/TypeScript class when both revisions expose its signature. For JavaScript this requires a `Class.prototype.method` target. The model repeats the same constructor arguments at every step. Prove expands positional constructor arguments to the adapter’s replay format. For Go, fx can choose arguments for a listed `NewType` constructor only when local discovery also found it compatible with the receiver.

If setup fails, `ai.rounds[].feedback[].setup_step` identifies the first failed call, starting at one. The status identifies the revision. The rejection category can guide another attempt. An incomplete sequence earns no comparison and stays visible in `skipped`. The provider can see a nearby guard on an inspected method. Exception text and results stay local.

For direct JavaScript and TypeScript functions, fx can request a callback trace. For Go functions, it can request scalar values with `$settable`, `$pointer` or `$as`. Use these fixtures as top-level positional arguments. The agent cannot combine them with a receiver, setup or prior calls. Typed Go calls reserve those three keys. Untyped calls keep them literal.

Inspect `coverage[].obstacles` for counts by target. For example, `go_argument` means the adapter could not bind a parameter. A `go_result` failure means it could not represent the return value. The agent receives these categories and can revise the next call. Neither counts as a successful comparison.

For rejected suggestions, `coverage[].rejections` groups failures by category. The fx agent also sees `feedback[].rejection` for its own rejected calls. For example, `bounds` suggests a longer collection and `missing_key` suggests checking the caller for a required field. These hints omit exception messages, keys and runtime values. A rejected suggestion supplies no evidence of equal behavior.

Inspect `ai.agent`, `ai.status` and `ai.stop_reason`. Each entry in `ai.rounds[]` can show `strategy`, `inspected_files`, `feedback`, `compared` and `changes`. Check remaining coverage gaps after `round_limit`, `input_limit` or `agent_stopped`. If `ai.status` is `agent_failed`, check the fx version and loopback access. Verify findings with `changes[].replay` offline.

### Rank changes with Jev

With permission to share the filtered excerpts and change categories, add `--decision-provider typesafe` or `--decision-provider vercel` to an `--ai` run. TypeSafe uses `TYPESAFE_API_KEY` or `JEV_API_KEY`. Vercel uses `AI_GATEWAY_API_KEY`. Use `--decision-model` to override the ranking model. This is a separate request and may incur charges. To rank offline findings without requesting or executing model-generated inputs, use `--ai --llm off --decision-provider typesafe` or choose `vercel`. In this mode inspect `decisions` alone. No input provider is needed.

Jev reviews the first difference for up to five eligible functions. It receives source, paths, names, outcome categories and whether a call came from a recording or base test. Arguments, outputs and replay commands stay local. Only `--share-pr-body --pr-body pr.md` sends the PR description. Review it first. Sensitive or oversized context can skip ranking.

Check `decisions.status` and follow each zero-based `decisions.reviews[].change_index`. Priority averages reachability, observability and double-weighted contract risk. With PR text, the description score can reduce priority by up to half. Scores are uncalibrated. They never change findings, local mention matches or the exit code.

### Check selected calls before execution

```sh
ci-kit prove --dry-run --base "$BASE" --head "$HEAD_SHA" --chosen choices.jsonl --json
```

Review `input_checks[]` before spending time on a comparison. Each row gives the file, function, number of supplied calls and separate base and head statuses. The preview reads committed blobs without importing modules or running workloads. It includes named setup calls. No argument values are printed.

- `missing_path` means the path did not resolve to a regular file.
- `name_unseen` means the last component of the function name did not occur as an identifier. Check the spelling, receiver and defining module. Re-exports and generated names can be legitimate.
- `name_seen` confirms only the spelling. A comment or unrelated scope can contain the same name.
- `unknown` includes implicit default exports and files outside the scan budget of 128 paths, 1 MiB per blob and 16 MiB total.

These are advisory. A one-sided match may be an API change. The preview never discards calls or certifies that a signature is valid.

### Stateful calls

Use `setup` for a sequence of functions in one Python or JS module or Go package. This example adds two items before observing the total.

```jsonl
{"path":"cart.py","function":"total","args":[],"setup":[{"function":"add","args":[4]},{"function":"add","args":[7]}]}
```

Each setup step takes a function, args and optional Python kwargs. Every setup call must return successfully. A failed setup is a skip. Only the last result is compared. Prove starts a fresh process per sequence on each side. For repeating one function with positional arguments, `"prior_args":[[5],[6]]` is shorthand. Choose one form. Up to 32 setup steps are allowed.

With `--sequence --inputs ordered.jsonl`, list plain calls to the same file in order, one per line. Prove checks each prefix independently, preserves repeated calls and embeds prior calls in the replay. This implies `--recorded-only`. Arguments are JSON snapshots. A sequence can establish shared state in the module, but cannot pass object references or an earlier return value from one step to the next.

### Python objects and follow-up calls

For a public factory, put up to eight operations in `then`. Each one runs on the preceding result. This lets a test exercise the object a factory returned. The final value or exception is compared. For example, construct a calendar from a date, call its public method and read the result's property.

```jsonl
{"path":"shop.py","function":"calendar_for","typed":true,"args":[{"$date":"2024-02-29"}],"then":[{"function":"advance","args":[{"$timedelta":{"days":1}}]},{"property":"day"}]}
{"path":"shop.py","function":"quote","typed":true,"args":[{"$new":"Order","args":[{"$decimal":"1.05"}]},{"$type":"int"}]}
{"path":"plan.py","function":"shipping","typed":true,"receiver":{"$new":{"$subclass":"Plan","fields":{"member_fee":0}},"args":[{"$date":"2024-02-29"}]},"args":[{"$date":"2024-02-29"}]}
```

The last example calls `shipping` on an instance of a configured subclass. Put the object in `receiver` and specify a single public method in `function`. A `$class` or `$subclass` receiver calls a class-level method. Prove constructs the receiver for this observation only. To share state across setup steps, use the named constructor form described below.

Use `prepare` to configure a fresh Python instance before calling its method. Here `matte` selects the receiver for `blend(3)`, then `intensity` reads the result.

```jsonl
{"path":"paint.py","function":"Mixer.blend","args":[3],"prepare":[{"property":"matte"}],"then":[{"property":"intensity"}]}
```

List up to eight public methods or properties. A step returning `None` keeps the current receiver. Any other result becomes the next receiver. Use `prepare` only for instance methods and omit `setup`, `prior_args` and `--sequence`.

With `typed: true`, the adapter recognizes these nested descriptors in arguments, keyword values, setup, preparation and follow-up calls. Ordinary input files keep literal JSON semantics. Use `{"$literal": ...}` to pass an unchanged subtree in a typed call. The method name in `then` must be public and each method needs an explicit `args` array. A property takes no arguments. Use explicit setup instead of `--sequence` for these calls.

| Descriptor | Meaning |
| --- | --- |
| `$date`, `$datetime`, `$time` | ISO string, including UTC offsets where supported |
| `$timedelta`, `$decimal`, `$bytes` | Duration keyword object, decimal string or hex string |
| `$tuple`, `$set`, `$frozenset` | JSON array of elements |
| `$ast` | A Python syntax node kind such as `Name`, `FunctionDef` or `Module`. Prove parses its own fixed example and supplies a fresh node. Unknown kinds are rejected. |
| `$iterator` | A JSON array of up to 512 items. Reads advance a single cursor. |
| `$callback` | Use `"identity"` to return the sole argument and record up to 64 calls. |
| `$type` | A common built-in type or a public class already in scope |
| `$new` | Project class name or nested class descriptor, with optional `args` and `kwargs` |
| `$class`, `$subclass` | New class name or project base class name, with optional public class attributes in `fields` |
| `$enum` | Name and a `members` object mapping names to values. Optional `member` selects a value. Repeat the same ordered definition within a call to share the type. |

Inspect input files as carefully as code. Constructors, class hooks, properties and methods execute project code. No descriptor evaluates a source expression. An invalid descriptor or a constructor outside the project produces a skip. When a supplied Python call resolves to a missing symbol in an imported module on one side and returns successfully on the other, the absent outcome is labeled `missing`. A failed import is a skip. An opaque object can hide a mutation even when its methods work. The report flags `opaque_argument_state`, still checks neighboring arguments and leaves a comparison with no findings partial.

### Observe a method that changes state

If both calls return nothing, read a public field or getter after the call. Inspect `before.after.observed` and `after.after.observed` in each change.

```jsonl
{"path":"counter.py","function":"Counter.bump","args":[],"observe":{"property":"value"}}
{"path":"counter.go","function":"Counter.Add","args":[[17],1],"kwargs":{"$new":"NewCounter","$observe":"Value"}}
```

For Python, use `observe` with a public property or `{"function":"value","args":[]}` for a zero-argument method. This checks the receiver. Use `then` instead to inspect a returned object.

The Go call runs `NewCounter(17)`, calls `Add(1)` and reads `Value()`. Prove prefers `New` and `NewT`. For structs with private fields, discovery shares the input budget across up to four compatible factories. A failed constructor leaves that call unverified. It can also use a same-package factory such as `NewStore` or `newStore` returning `T` or `*T` with an optional error. Supply up to four scalar or slice arguments. Pointers to those types are supported. Omit variadic options. Each call constructs a fresh receiver. Discovery looks for getters of fields the method touches. For methods without a return value or getter, Prove can compare recorded HTTP responses, callbacks or diagnostics after construction. Go stream inputs also support common reader, writer, seeker and closer interfaces.

### Construct a receiver

Use a public Python context manager to scope a single method call. The first input constructs the receiver. Prove enters `partition("team")`, calls `get("key")` and exits the context. Use a method decorated with `contextlib.contextmanager` and up to four positional arguments. Omit setup and follow-up steps.

```jsonl
{"path":"table.py","function":"Table().get","typed":true,"args":[{"args":[],"context":{"function":"partition","args":["team"]}},"key"]}
```

For a JavaScript factory exposing its prototype as `units.ops`, use `$factory` to call `units(1)` before `shift(2)`. Prove checks that the returned object uses the exposed method. A `toJSON` or primitive `valueOf` projection can hide internal changes. Inspect `after.receiver` for mutations when the method returns a scalar.

```jsonl
{"path":"units.cjs","function":"ops.shift","typed":true,"args":[{"$factory":[1]},2]}
```

For a Go wrapper, name the stream fields and their declared types in `$streams`. Supply only the method arguments. Inspect `after.args[0].streams` for bytes, read positions or the HTTP response. Other fields start at their zero values.

```jsonl
{"path":"journal.go","function":"relay.Send","typed":true,"args":["paid"],"kwargs":{"$streams":{"ResponseWriter":"net/http.ResponseWriter","audit":"io.Writer"}}}
```

### Compare Go output parameters

Use `$out` for a pointer passed through `any` or an empty interface. For example, if `Read` accepts a string and a destination, this call passes a fresh `*int` initialized to zero.

```jsonl
{"path":"decode.go","function":"Read","typed":true,"args":["42",{"$out":"int"}]}
```

Choose `any`, `int`, `bool`, `string`, `object` (a string-keyed map) or `array` (a slice). Inspect `after.args` for mutations. Prove preserves the Go type of each captured value and skips cyclic or opaque data. It generates up to 16 destination calls for functions with a text, byte slice or reader input, one empty interface and a single error result.

### Read a Go channel

When a function returns a single receive-capable channel, compare the emitted items in order. Prove generates up to 12 calls. For a reviewed input, request a drain explicitly.

```jsonl
{"path":"events.go","function":"Events","typed":true,"args":[],"kwargs":{"$drain":true}}
```

The channel must close within 100 ms after return and fit 64 items and 16 KiB of serialized values. A struct with hidden fields can expose a public `String` projection alongside its visible fields. This can miss changes in private state. A nil, stalled, oversized or unsupported stream leaves a `go_stream_` skip. Prove never closes a project channel.

If a method needs private state, check for a caller in the same package. Prove can follow a chain of state functions to a producer that starts the loop and returns its output channel. For receivers without a usable setup, discovery can also follow statically bound calls up to eight levels and add up to four public callers within the existing limit of 24 indirect targets. If generated calls hit nil pointers and no direct comparison succeeds, a separate Go build traces entry through successful generated callers. With `--explore`, tracing covers other unexercised targets and can guide new combinations of input values. It retries up to 12 accepted caller inputs within 12 seconds or one third of the remaining time, whichever is shorter.

`coverage[].entered_via` identifies a caller that reached the target on both sides with the same input and reproduced both ordinary results. Entry alone cannot establish which branches ran. This evidence leaves direct comparison counts and unresolved results unchanged.

### Compare Go diagnostics

A validator can return the same boolean while reporting a different error. Supply a recorder for an interface with `Errorf(string, ...any)` and an optional `Helper()` method.

```jsonl
{"path":"order.go","function":"Validate","typed":true,"args":[{"$diagnostics":true},4,6]}
```

Read the messages in `before.after.args[0].diagnostics` and `after.after.args[0].diagnostics`. More than 32 messages, more than 16 KiB of text, invalid UTF-8 or additional required methods leave the input unsupported.

### Exercise Go callbacks and HTTP handlers

Pass a recorder for a package-local exported interface to compare emitted events. Each method must be exported and return either nothing or one supported event sink. Prove records up to 32 calls across the interface and its nested sinks, within 16 KiB. Inspect `after.args[0].calls` for the method names and arguments.

```jsonl
{"path":"events.go","function":"Publish","typed":true,"args":[{"$interface":"Events"}]}
```

Use a callback to observe calls even when the return value stays the same.
The callback returns the zero value for each result in its signature.

```jsonl
{"path":"exports.go","function":"Export","typed":true,"args":[{"$callback":"zero"}]}
```

For `Export(write func(int)) int`, compare `after.args[0].calls` in each
outcome. More than 32 invocations or 16 KiB of captured arguments make the
input unsupported.

To exercise middleware, pass a downstream handler and send an in-memory
GET to the returned handler. For a function that takes a response writer
and request directly, pass both as arguments.

```jsonl
{"path":"exports.go","function":"Protect","typed":true,"args":[{"$handler":true}],"kwargs":{"$serve":"/invoices/42"}}
{"path":"exports.go","function":"Serve","typed":true,"args":[{"$response":true},{"$request":"/invoices/42"}]}
```

The downstream handler records calls and responds with HTTP 204. Compare
the status, sent headers and body. The middleware example returns them
in `value`. The direct example records changes under `after.args[0]`.
Prove tags non-UTF-8 bodies with `$bytes` and encodes them as base64.
If a factory returns `func(http.Handler) http.Handler`, pass the factory's
arguments and set `$serve`. Prove supplies the downstream handler. Inspect
`value.downstream.calls` for the requests it received.
The fixtures use `net/http/httptest` without starting a server.

### Check Python iterator consumption

```jsonl
{"path":"queue.py","function":"first","typed":true,"args":[{"$iterator":[11,13,17]}]}
```

Prove reads nested iterators in the order a caller would consume groups, before advancing the outer stream. Returned iterators share a limit of 512 items per result. Exceeding it leaves the result unsupported.

A function can return `11` on both commits but consume an extra item. Inspect `after.fixtures[0].$iterator` in each outcome for the number of items read. Use `{"$callback":"identity"}` as an argument to check which values a function passes to a callback.

### Supply a Python clock, database or HTTP client

Use `typed: true` when the function accepts a dependency as an argument. These examples pass a fresh object to each call. They leave global APIs alone.

```jsonl
{"path":"plan.py","function":"expires","typed":true,"args":[{"$clock":"2026-12-31T23:59:59Z"}]}
{"path":"store.py","function":"count","typed":true,"args":[{"$sqlite":{"tables":{"items":{"columns":["id","name"],"rows":[[1,"pen"]]}}}}]}
{"path":"cart.py","function":"load","typed":true,"args":[{"$http":[{"method":"GET","url":"https://shop.invalid/items","status":200,"json":{"price":20}}]}]}
```

- `$clock` takes an ISO timestamp with an offset. Call the clock or use `now()`, `today()` or `time()`.
- `$sqlite` supplies an in-memory SQLite connection. Use simple identifiers and scalar cells in up to eight tables, 16 columns each and 128 rows total. Only seeded tables are observed.
- `$http` matches the method and URL exactly. Add `request_json` to match a body. Use `get`, `post` or `request` and read `status_code`, `text` or `json()`. An unmatched request invalidates the fixture. The client never connects to the network.

A call or setup sequence can use up to 16 fixtures. Each HTTP client supports 16 routes. Each client or clock records up to 64 calls. Inspect changed tables, route indexes and clock calls under `after.fixtures` in the outcome.

### Call a returned JavaScript function

For `makeDiscount(10)(47)`, supply the factory arguments in `args` and the next call in `then`.

```jsonl
{"path":"price.ts","function":"makeDiscount","args":[10],"then":[{"invoke":[47]}]}
```

Use up to eight `invoke` steps. Prove awaits each result and compares the final value or exception and argument mutations. A non-callable intermediate result leaves the input unsupported. Prove also generates examples for simple returned functions and arrows. In JavaScript, it can follow one call to an exported helper that returns a closure and invokes a callback with `call` or `apply`. It tracks reordered arguments and skips ambiguous helper names.

For an event handler, use `{"$callback":"trace"}` as a direct argument with `typed: true`. The handler returns `undefined`. Each entry in `after.callbacks` records the zero-based argument index and the arguments received, in call order. The trace ends when the function or its returned promise settles. More than 64 calls or an argument that cannot be captured makes the trace unsupported.

For a callback argument, set `typed` and use `{"$callback":"args"}`. The callback returns its arguments and a `receiver` of `"owner"` when called on its original object, otherwise `null`. No source code is accepted. Use `$literal` to preserve a subtree as data.

```jsonl
{"path":"hooks.js","function":"prefix","typed":true,"args":[{"$callback":"args"},"a"],"then":[{"invoke":["b"]}]}
{"path":"hooks.js","function":"bind","typed":true,"args":[{"run":{"$callback":"args"}},"run"],"then":[{"property":"run","invoke":[3]}]}
```

The second example calls the returned object’s own `run` function without a receiver to test binding. TypeScript requires explicit callback fixtures.

### Check a JavaScript queue

Pass `$queue` as the first argument of a factory that accepts a worker
and returns a queue with `push(item, callback)`. This example submits
two jobs with concurrency one.

```jsonl
{"path":"jobs.js","function":"createQueue","typed":true,"args":[{"$queue":[1,2]},1]}
```

For `push(item, priority, callback)`, supply one priority per item in
the same descriptor, such as `{"$queue":[1,2,3],"priorities":[3,2,1]}`.

The worker returns each value asynchronously through its callback.
Compare worker calls and completions in order. Supply up to eight safe
integers and at most two limits from 1 to 8. Missing completions after
150 ms, duplicate callbacks and opaque results leave the call unsupported.

### Initialize a Go receiver

For `New(&Options{Limit: Limit{Max: 712}}).Full(712)`, put the constructor arguments in the first array. The remaining arguments go to the method.

```jsonl
{"path":"box.go","function":"Box.Full","args":[[{"Limit":{"Max":712}}],712],"kwargs":{"$new":"New"}}
```

Both revisions must accept the options. Prove supports a local struct or a pointer to one, with exported scalar fields and nested structs up to three levels and 24 fields in total. Unknown keys, private fields and custom codecs leave the call unverified. Prove can also extract an immediate constructor and method call from a sibling test without running that test.

### Capture Go writer output

For a method that needs a buffered writer, name a same-package constructor with signature `New…(io.Writer) *T`. Omit the receiver from `args`.

```jsonl
{"path":"writer.go","function":"Writer.Write","args":["example"],"kwargs":{"$writer":"NewWriter"}}
```

Prove supplies a fresh buffer and calls `Flush()` or `Flush() error` when available, unless the target is `Flush` itself. Compare the base64 bytes in each outcome’s `after.writer` and any `after.flush_error`. For a plain receiver, omit `$writer` and keep the receiver as argument zero.

### Pass a reflected Go struct

For a Go interface argument, use `{"$as":"*int64","value":1}` with `typed: true` to select the concrete type. Discovery uses local type assertions and switches. Supported choices include built-in scalars, slices and pointers to scalars.

For a writable `reflect.Value`, use `{"$settable":1}`. For a reflected pointer, use `{"$pointer":1}`. Inspect the state after the call for mutations.

For a direct `reflect.Value` parameter, use `typed` with `$struct`. Without `typed`, the object stays a map.

```jsonl
{"path":"fields.go","function":"Inspect","typed":true,"args":[{"$struct":{"Name":"abc","Count":2}}]}
```

Use up to eight exported fields with string, number or boolean values. Names must match `[A-Z][A-Za-z0-9_]{0,31}`. Prove sorts fields by name.

### Record a committed workload

`--record` runs the named workload on a third, disposable copy of the **base** commit. Only inputs to changed source files are collected. The head's tests supply no recordings. Use a trusted workload with sanitized data and no credentials. Choose one command that matches the project.

```sh
ci-kit prove --sandbox "$image" --base origin/main --record pytest:tests --save-inputs old.jsonl
ci-kit prove --sandbox "$image" --base origin/main --record examples/cart.py --sequence
ci-kit prove --sandbox "$image" --base origin/main --record examples/cart.cjs --sequence
ci-kit prove --sandbox "$image" --base origin/main --record examples/fees.mjs --recorded-only
ci-kit prove --sandbox "$image" --base origin/main --record go:internal/cart --recorded-only
```

- Python accepts a committed script or `pytest:path` with pytest available in the isolated interpreter. Prove wraps synchronous functions and simple instance, static and class methods when imports finish. Instances need ordinary construction and JSON-compatible fields. Standalone recording captures only the first method on a fresh receiver. For repeated calls or a public `@property` read after a method, use `--sequence`. Call the first method immediately after construction. Ambiguous receiver identity and external field mutations can prevent replay. Decorators, generators and async functions can be missed.
- CommonJS accepts a committed script and tracks calls through `require` exports. Frozen properties and getters can be missed.
- ES module recording uses Node 24 with `module.registerHooks`. It tracks direct function, `const` and default exports, including erasable TypeScript. Wrappers can affect identity and cycles. Re-exports, mutable bindings and custom loaders may need explicit calls. Limits are 128 changed modules, 256 KiB per module and 256 direct declarations per module.
- For a directly exported JavaScript or TypeScript class, use `--record script.mjs --sequence`. Construct one instance per class and call its first synchronous method immediately. Prove saves constructor arguments before mutation and reuses the instance for later calls. Public fields must be JSON-compatible. Subclasses, overridden methods, external field writes and arguments to a constructor with zero declared length can prevent capture.
- Go accepts `go:.` or `go:relative/directory`. It instruments a temporary copy of the selected package, then runs its base tests offline. Use named JSON-compatible arguments. Interfaces, custom encodings and hidden state can prevent capture. Skipped Go inputs no longer consume the 1,024 slots for captured calls. The recorder stops at 8,192 failed encodings or 1,024 distinct calls. A further attempt adds `recording_limit` to the report.
- By default each distinct recorded input is tried independently. For a short, sequential Python or Node script, add `--sequence` to preserve repeated calls and their order. This mode expects up to 33 top-level calls into one changed file. Avoid concurrency, nested workloads and test suites in this mode.
- A recording is a source of examples. Instrumentation can change behavior. Prove runs both comparison snapshots without recording instrumentation. Capture is bounded to 1,024 calls and 4 KiB per call. A failing workload stops the command. Check skips for incomplete capture. Short Python and Node workloads have a 12-second process budget. Go tests have 60 seconds within the overall deadline.

### Supply or reuse a corpus

For the reviewed four-function example, the following saves the checked calls for reuse.

```sh
ci-kit prove --trust --base HEAD^ --inputs calls.jsonl --pr-body pr.md \
  --save-inputs checked.jsonl --json > report.json
ci-kit prove --trust --base HEAD^ --recorded-only --inputs checked.jsonl
```

By default the CLI prioritizes explicit calls, including callers in unchanged files. It adds visible base-test literals, probes derived from changed functions on both sides and variations of examples. A supplied input can exercise a caller when automatic discovery misses a helper.

For Python arguments, Prove can use a local dataclass annotation or type guard to construct an instance. It also follows literal syntax dispatch tables through constructor arguments and loops. Discovery never evaluates annotations.

Python can build nested inputs from aliases, comprehensions and lookups keyed by another argument. If a constructor stores a required argument on the instance, Prove can use lookups in a method or one direct helper to choose that argument. Each replay calls the constructor. If a method reads a collection, Prove can prepare it through a public method that appends or extends the collection with its argument. The replay includes this setup in `prepare`.

JavaScript can combine a text field, a numeric boundary and a boolean guard in one object. Prove recognizes simple member paths, array indices 0–7 and common case and whitespace conversions. These guesses leave TypeScript’s annotation-based inputs unchanged.

Python probes infer row widths from tuple unpacking and common starred calls. Explicit row-length checks also get short and long rows. For constructors that dispatch on syntax node types, Prove can pass `$ast` fixtures and choose method arguments from field reads. For a local instance in a base test, Prove can extract a literal constructor, up to four prior public calls and the changed method. It can read a property or call a zero-argument getter in the following assertion. A branch, reassignment or nonliteral argument stops that sequence.

Python probes also use simple branch predicates, examples from short literal regular expressions, string constraints, numeric scaling boundaries and typed examples inferred from supported annotations or type checks. For methods that depend on instance state, Prove can infer some preparation and follow-up steps from how public members read and write attributes.

TypeScript uses a bounded subset of type annotations and skips generic neighbor mutations. `--recorded-only` restricts execution to exactly the supplied unique calls, including `--chosen` and `--proposals`. The [optional Python recorder](../scripts/prove-record/README.md) captures runtime calls in a trusted test process.

`--save-inputs` writes compared inputs to a new private file only if calls were compared. It never replaces an existing file. Keep recordings, reports and shell history private. They contain literal input data, return values and potentially PR text. Replay uses reversible base64url encoding. The limit is 32 KiB per case, 8 MiB per input file and 2,048 distinct calls per function by default. Set `--max-inputs` between 1 and 10,000. The default `--timeout 110s` is a work budget. Git setup and cleanup can add time.

## Read a result

For a change from `subtotal >= 50` to `subtotal > 50`, the report shows `shipping(50)` returning `0` on the base and `5` on the head. Inspect `changes[].replay` and run it from that checkout. It carries both immutable SHAs and the call. The original input file is unnecessary. Preserve the runtime, dependencies and sandbox. Never evaluate commands from untrusted reports.

- If a worker exits unexpectedly, Prove can split independent test and generated inputs into smaller batches. Both revisions use the same partitions. Recovery gets up to 16 additional pairs and three seconds per batch, with 32 pairs per run. Unresolved inputs keep their failure reason. `unstable_batch` means the entire batch recovered only after splitting. Neither result can establish a clean pass.
- Each difference must reproduce twice in fresh processes with only the call and any explicit setup. Pending confirmations rotate across functions so the first target cannot consume the entire confirmation budget. The result compares returned data, exception type or Go error, and observable argument mutations. JSON object keys are compared independent of order. JS Maps retain iteration order. Exact temporary snapshot prefixes are normalized. State left on disk may persist within one comparison.
- Python starts the standard library’s global `random` generator with seed 0 on both sides before loading project code. Confirmations use seeds 1 and 2. For JavaScript and TypeScript, V8 uses paired seeds 1, 2 and 3 for `Math.random()`. A difference must keep the same results across all three runs. This can miss differences specific to one random draw. Independent generators, system entropy, clocks and explicit reseeding remain uncontrolled.
- The input source is `contract`, `recorded`, `chosen`, `proposed`, `test`, `generated`, `ai` or `replay`. An automatically generated call rejected by the base is skipped unless you pass `--include-rejected`. Explicit examples and base test calls also check error-to-success transitions. Exception message wording is ignored in Python and JavaScript.
- `--pr-body pr.md` sets `mentioned` to a literal match heuristic. A line must name the function and separately give an argument, keyword value or result. For example, `fee(amount=5)` matches the value `5`. The strings `-5` and `5.2` do not. Quote empty strings and values made up of whitespace or punctuation. Inspect `evidence` for the matching line. False means no such match was found. Null means unknown. A match does not prove intent. Unmentioned concrete examples and new exceptions usually come first. Small numeric differences appear later when every changed value in the return is within a relative tolerance of `1e-12`. This includes nested results. Integer-only differences, changes to or from zero, magnitudes at or above 2⁵³ and calls with side effects keep their usual priority. Every difference keeps its exact values and exit status.
- Check `status`, `compared`, `sources` and `skipped` together. The `coverage` array gives the unique inputs selected, usable pairs and confirmed changes for each target. `exercised` counts targets with at least one comparison. A discovered target with no usable pairs prevents an unchanged result. A comparison does not prove that the edited line executed. `indirect_exports_only` means the tool tried a small JS module’s public surface without locating the changed function.
- For Python, `line_coverage[]` lists the edited lines observed on each side during usable calls, including indirect calls and setup. Compare them with preview `edits[]`. This excludes initial module loading, background threads and rejected or unconfirmed probes. The trace records up to 65,536 hits per process. It can miss code where a debugger is active. Confirmations run without tracing. A line hit alone cannot show which branches were taken. An empty list can also mean the edits were comments or declarations.
- When ordinary discovery misses a direct JavaScript target, Prove can follow a local package link and trace the public caller. This fallback considers up to 12 files. A match requires evidence on both sides and a repeat without instrumentation. Use `--explore` for broader tracing and new input combinations. Plain JavaScript can report edited lines reached during a synchronous call. The worker uses an in-process Node inspector session with up to 64 breakpoint locations and 1,024 installations per batch. It skips transformed files, ambiguous locations, asynchronous continuations and typed fixtures. An unavailable inspector leaves coverage unknown.
- With `--explore`, Prove also follows relative JavaScript imports and re-exports through up to six hops from a nearby package entry or sibling. For an indirect JavaScript export, `line_coverage[].verified_caller` names a public call that reached every edited line in that file on both sides with the same input and reproduced its matching results without instrumentation. This resolves `indirect_exports_only` for that file. Prove checks up to 12 files. Other skips still count.
- `js_timeout` means a call exceeded its allowance, or its batch could not resume. A generated call gets 750 ms and a supplied call gets five seconds within a 12-second batch budget. The count includes calls left unrun after the restart limit. After a stall, the adapter can restart independent calls in fresh processes up to three times. A stateful sequence stops. Calls run in a Node worker so the parent can interrupt synchronous loops. Modules that require the main thread may fail. Import and startup still count toward the batch budget. JS and TS run supplied and generated calls in separate batches.
- Go skip reasons starting with `go_receiver`, `go_argument`, `go_snapshot` or `go_result` identify failures to bind the receiver or argument, capture argument state or serialize the return value. For plain structs you can supply unambiguous direct exported field names or their JSON names.
- For `runtime_unavailable`, check the interpreter on PATH. For `module_unavailable`, check the dependencies in the image or the active virtual environment. For `syntax_or_loader`, verify the language version and loader. These are hints based on a bounded portion of runtime diagnostics. The CLI does not print process logs. A change can coexist with skips or a timeout.

| Exit | Interpretation |
| --- | --- |
| 0 | Preview, no applicable files (`no_targets`), or no difference among usable calls (`unchanged`). |
| 1 | At least one confirmed behavior difference. Inspect the report even after a timeout. |
| 2 | Invalid input, runtime failure, partial coverage, inconclusive result or timeout without a confirmed difference. |

With `--json`, completed comparisons write a report to stdout. Setup errors write the standard error object to stderr. `ci-kit schema prove` lists the fields and flags.

## Runtime coverage

| Runtime | Supported starting points | Common gaps |
| --- | --- | --- |
| Python 3.9+ | Functions, coroutines, finite generators and iterators up to 512 items within the 16 KiB outcome limit, properties, methods, namespace packages, JSON arguments and kwargs, dates, decimals and some dataclasses | Missing dependencies, hidden fields, decorated functions and complex objects |
| JavaScript and TypeScript | CommonJS and ES module exports, explicit re-exports, prototype methods, async calls, generators, Maps, Sets and typed arrays | Bundler aliases, JSX, custom loaders and complex types. Use Node 24 for erasable TypeScript. Prove can transform some additional syntax in local TypeScript dependencies. Prove uses runtime source maps to locate transformed functions and methods. With `--resolve-js`, it can remove named imports used only in type positions while keeping module side effects. Unmapped signatures can require explicit calls. Prove follows one named import for local TypeScript types. It can compare a returned class instance through a data method named `toJSON` on the instance or its immediate prototype. |
| Go 1.22.2+ | Same-package callers, unexported functions, variadic calls, multiple results, panics, errors, simple streams and methods | Generic functions without concrete callers, custom build tags, cgo and missing modules. Vendor dependencies or stage a reviewed offline Go module cache. |
| JDK 17+ | Public static methods and zero-argument instances, primitive and boxed values, strings, one-dimensional arrays, exceptions and setup calls | Ambiguous overloads, complex objects, annotation processing, external jars and custom builds |

Use `Class.method` for the top-level Java class matching the filename. For example, supply `{"path":"src/main/java/shop/Cart.java","function":"Cart.price","args":[20]}`. Prove needs both `javac` and `java`. It compiles from source with annotation processing disabled. It can read direct literal calls in the base class’s adjacent or mirrored `CartTest.java` and `CartTests.java` without running JUnit.

A Go function or method can move between files in the same package directory. Prove checks the package and receiver-qualified name and requires the named file on at least one revision. Required calls must match the base file. A missing declaration gives `base_declaration_unavailable` or `head_declaration_unavailable`.

For Go arrays, slices and string-keyed maps of one numeric type, prove uses `$complex` for real and imaginary parts and `$float` for NaN and infinities. This includes nested collections. The outcome’s `after.numeric_results` maps each encoded result’s zero-based index to its type, such as `[]complex128`. Keep this field in `expect` to distinguish encoded numbers from literal maps with those keys.

For a Go function returning a struct with private state and an optional trailing error, use a public zero-argument method with one result. The report identifies the method and its return value. Missing methods, a nil receiver or unreadable results leave the call unverified. Discovery tries simple getters and in-memory requests for concrete HTTP handlers. It skips opaque results that would otherwise serialize as an empty object.

```json
{"path":"queue.go","function":"NewQueue","args":[3],"typed":true,"kwargs":{"$read":"Count"}}
```

Python captures public data slots and bounded containers, including dictionary views and deques. For a returned sequence with a length and integer indexing, it reads up to 512 elements and checks that the next index raises `IndexError`. This observes sequence contents. Private slots are never read as fields.

Prove can call JavaScript methods on exported instances with their original receiver. For Python methods with required constructor arguments, name the function `Cart().total` and supply `{"args":[10]}` as argument zero. For an explicit Python call, a short chain like `Cart().summary.total` traverses public properties before invoking the last member. For JS use `Cart.prototype.total` and `[10]` as argument zero. In named setup calls repeat the same constructor arguments to reuse an instance. For Go methods supply the receiver as argument zero on every call. Go probes accept `"background"` for a background context and a string for initial stream contents. For a `reflect.Value` argument, pass a JSON scalar, array or object. `null` creates an invalid value. Reflected results include the Go type. Inaccessible fields and cycles can prevent comparison.

Discovery follows some changed constants and callers, including nearby files. For small JavaScript modules with bound exports, the CLI uses a matching declaration or runtime arity to try indirect calls. Discovery can miss renames, added or removed functions, re-exports and complex call graphs. The comparison covers serialized outcomes and argument mutations. Network interactions, external databases, logs, side effects on disk and timing differences require separate checks. Rechecks reduce noise but cannot prove determinism.

### Opt-in project layouts

Choose the same loader and dependency layout that the project uses. Both options apply to both revisions and are carried in the replay command. Neither downloads missing dependencies.

- `--go-import example.org/team/project` places each revision under a separate temporary `GOPATH/src/example.org/team/project` and sets `GO111MODULE=off` for Go builds and base tests. Use the canonical import path of the checkout for legacy projects with internal imports or GOPATH-style vendoring. This explicitly disables module mode even if a `go.mod` exists. It never mounts the developer's GOPATH. For Docker, the snapshot is mounted under `/gopath/src/`. Go also searches [staged dependencies](../scripts/prove-runtime/README.md#legacy-go-dependencies) under `/opt/prove-gopath/src/` in the pinned image.
- `--resolve-js` enables a local ESM fallback for projects normally built with an extension-resolving loader. After native resolution fails for a relative extensionless import, it tries a unique matching `.js`, `.mjs` or `index.js` inside the checkout. For an extensionless package subpath such as `tools/parser`, it retries `tools/parser.js` through Node after a module lookup failure. Package export restrictions still apply. Prove never adds extensions to bare package names. It requires Node with `module.register`. This setting applies to comparison and discovery. The Node recorder continues to use the project's own loader.

## GitHub Actions

Use the [Prove action](../actions/prove/README.md) to require reviewed calls. It checks the base contract, publishes aggregate counts and deletes the private report. Set `discover: "true"` to include discovery.

### Run the CLI directly

Use a dedicated disposable runner with Docker, jq, a trusted prebuilt ci-kit binary on PATH and a preinstalled runtime image. Set the repository variable `PROVE_RUNTIME_ID` to that image's full local SHA-256 ID. This opt-in example skips fork and Dependabot PRs. Keep the runner free of secrets. Do not build the tool or runtime image from a PR under review. Configure runner access outside the workflow so an edited workflow cannot gain privileges.

```yaml
name: Compare behavior
on: pull_request
permissions:
  contents: read
jobs:
  prove:
    if: github.event.pull_request.head.repo.full_name == github.repository && github.actor != 'dependabot[bot]' && github.event.pull_request.user.login != 'dependabot[bot]'
    runs-on: [self-hosted, ephemeral-prove]
    timeout-minutes: 5
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262
        with:
          fetch-depth: 0
          persist-credentials: false
      - name: Compare the PR commits
        shell: bash
        env:
          BASE: ${{ github.event.pull_request.base.sha }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          IMAGE: ${{ vars.PROVE_RUNTIME_ID }}
        run: |
          set -euo pipefail
          body="$RUNNER_TEMP/pr.md"
          report="$RUNNER_TEMP/prove.json"
          jq -r '.pull_request.body // ""' "$GITHUB_EVENT_PATH" > "$body"
          code=0
          ci-kit prove --sandbox "$IMAGE" --base "$BASE" --head "$HEAD_SHA" \
            --pr-body "$body" --json > "$report" || code=$?
          if [[ -s "$report" ]]; then
            jq '{status, targets, exercised, compared, changes: (.changes | length), skipped: (.skipped | length)}' "$report"
          fi
          exit "$code"
```

Only the aggregate is logged. Review the full evidence in a private environment. Never grant a PR write access for this job. The example preserves exit 1 even for a deliberate change.

To enforce [reviewed calls](#require-reviewed-calls), merge the contract first. Add `--gate .ci/prove.jsonl --recorded-only` to the comparison command above. Keep `exit "$code"`. Test a passing PR and a deliberate regression, then require the `prove` check in the base branch ruleset. Protect workflow edits separately. This job skips forks and Dependabot, so those PRs receive no comparison.

### Measure before gating

Use the [shadow runner](../scripts/prove-shadow/README.md) to compare a preselected cohort in a disposable VM. It checks each replay and emits aggregate counts, control noise and timings. Repeat the same cohort with [archived suggestions](../scripts/prove-shadow/README.md#repeat-with-archived-proposals) to measure how many proposed calls ran and replayed. Include selection time separately. Review incomplete controls alongside reports. Measure detection and noise before extending a required check to automatic discovery.

## Checks for coding agents

An agent already reviewing a PR can select inputs locally without giving a model provider access to the diff. Use the [ci-kit skill](../skills/ci-kit/SKILL.md#compare-behavior-before-handing-off-a-pr) or give the agent this task.

> Read `ci-kit prove --dry-run --json` for the pinned revisions and line ranges. Inspect both implementations and real callers. Select up to 25 valid calls per behavior, including a normal case and the smallest examples on either side of the changed condition. Check defaults, units, precision and sequences. Put only calls in a private JSONL file. Use path, function, args and optional kwargs or setup. Do not include outputs, run untrusted code locally or send source to a provider.

Run both input sets with the same snapshots. The CLI attributes duplicate inputs to the first source, starting with `--gate` when present, then `--inputs`. Use `--recorded-only` to omit discovery and generated neighbors. Saving and reloading a corpus via `--inputs` labels those calls as recorded.

```sh
ci-kit prove --sandbox "$image" --base "$BASE" --head "$HEAD_SHA" \
  --inputs old.jsonl --chosen choices.jsonl --pr-body pr.md --json
```

If time remains, use the first report to choose a second set. Look for targets with no usable call, edited lines absent from either revision’s trace and callers whose setup never completed. Use typed inputs and a public follow-up operation when a primitive stand-in is rejected. Revisit interactions even on lines already reached. Keep the revisions fixed and count both comparison passes, input selection and setup against the latency budget.

Before calling a PR done, verify the base and head, check the file preview, then compare in isolation. For each high-priority change, inspect the input and both outcomes. Replay the exact call, check the caller's contract and add a focused regression test if the behavior is unwanted. State uncovered targets explicitly. A zero count on an untested path is unknown.

For local development see the [synthetic trial](../scripts/prove-trial/README.md). It checks the machinery. The [independent evaluator](../scripts/prove-eval/README.md) requires a sealed data set and a separate hidden assertion that passes on the fixed revision and fails on the buggy revision. Keep model access, hidden tests and test-specific hints out of both candidate snapshots. No performance target is claimed by this preview.
