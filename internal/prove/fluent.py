"""Derive receiver configuration and observations from the class syntax.

Keep generated calls on public members and leave explicit examples unchanged.
No project objects are created during discovery.
"""


def _returned_copy(fn, receiver):
    """Recognize a fresh receiver returned by a conventional copy method."""
    if not fn.body or not isinstance(fn.body[-1], ast.Return):
        return
    result = getattr(fn.body[-1].value, "id", None)
    if not result or result == receiver:
        return
    for stmt in fn.body[:64]:
        if not (isinstance(stmt, ast.Assign) and len(stmt.targets) == 1
                and getattr(stmt.targets[0], "id", None) == result):
            continue
        call = stmt.value
        if not isinstance(call, ast.Call) or len(call.args) != 1:
            return
        arg = call.args[0]
        if (_simple_ref(call.func) in ("copy.copy", "copy.deepcopy") and getattr(arg, "id", None) == receiver
                or _simple_ref(call.func) == "object.__new__" and _simple_ref(arg) == receiver + ".__class__"):
            return result
        return


def method_effects(fn):
    positional = fn.args.posonlyargs + fn.args.args
    if not positional or fn.name.startswith("_"):
        return None
    decorators = [getattr(d, "id", "") for d in fn.decorator_list]
    if decorators not in ([], ["property"]):
        return None
    receiver = positional[0].arg
    clone = _returned_copy(fn, receiver)
    reads, writes = set(), set()
    fluent = False
    for node in itertools.islice(ast.walk(fn), 1500):
        if isinstance(node, ast.Return) and isinstance(node.value, ast.Name) and node.value.id == receiver:
            fluent = True
        if not isinstance(node, ast.Attribute) or not isinstance(node.value, ast.Name):
            continue
        if isinstance(node.ctx, ast.Load) and node.value.id == receiver:
            reads.add(node.attr)
        elif isinstance(node.ctx, ast.Store) and node.value.id == (clone or receiver):
            writes.add(node.attr)
    operation = None
    if decorators:
        operation = {"property": fn.name}
    elif len(positional) == 1 and not fn.args.kwonlyargs and not fn.args.vararg and not fn.args.kwarg:
        operation = {"function": fn.name, "args": []}
    # Only infer an observation for a direct field getter. Other public
    # methods may themselves mutate the receiver or talk to an external API.
    getter = None
    body = fn.body[1:] if ast.get_docstring(fn, clean=False) is not None else fn.body
    if operation and len(body) == 1 and isinstance(body[0], ast.Return):
        result = body[0].value
        if isinstance(result, ast.Attribute) and isinstance(result.value, ast.Name) and result.value.id == receiver:
            getter = result.attr
    return reads, writes, fluent, operation, getter, clone


def sequence_writer(fn):
    """Recognize a public method that only adds its argument to a collection."""
    args = fn.args.posonlyargs + fn.args.args
    if (len(args) != 2 or fn.args.kwonlyargs or fn.args.vararg or fn.args.kwarg
            or fn.decorator_list or not isinstance(fn, ast.FunctionDef)):
        return
    body = fn.body[1:] if ast.get_docstring(fn, clean=False) is not None else fn.body
    if (len(body) == 2 and isinstance(body[1], ast.Return)
            and getattr(body[1].value, "id", None) == args[0].arg):
        body = body[:1]
    if len(body) != 1 or not isinstance(body[0], ast.Expr):
        return
    call = body[0].value
    if (not isinstance(call, ast.Call) or call.keywords or len(call.args) != 1
            or getattr(call.args[0], "id", None) != args[1].arg
            or getattr(call.func, "attr", None) not in ("extend", "append")):
        return
    field = call.func.value
    if isinstance(field, ast.Attribute) and getattr(field.value, "id", None) == args[0].arg:
        return field.attr, call.func.attr


def sequence_configs(fn, writers, helpers):
    # Reuse the reader's field paths. Only prepare a collection the
    # reader actually indexes, directly or through a same-class helper.
    params = fn.args.posonlyargs + fn.args.args + fn.args.kwonlyargs
    stored = {field: ("." + field,) for field, _ in writers.values()}
    if not stored or not params:
        return
    for shape in structured_probes(fn, params, set(), {}, stored, helpers):
        for name, (field, op) in writers.items():
            rows = shape.get("." + field)
            if name == fn.name or not isinstance(rows, list) or not rows:
                continue
            if op == "append" and len(rows) != 1:
                continue
            value = rows if op == "extend" else rows[0]
            if len(encode(value)) <= 1024:
                yield [{"function": name, "args": [value]}]


def method_plans(cls):
    plans, writers, helpers = {}, {}, {}
    for fn in cls.body:
        if isinstance(fn, FUNCTIONS):
            helpers[fn.name] = fn
            effects = method_effects(fn)
            if effects:
                plans[fn.name] = effects
                if writer := sequence_writer(fn):
                    writers[fn.name] = writer
        if len(plans) == 128:
            break
    return plans, writers, helpers


def stateful_inputs(method, analysis, inputs):
    if not analysis:
        return
    plans, writers, helpers = analysis
    if method not in plans:
        return
    reads, writes, fluent, _, _, clone = plans[method]
    configs, observations = [], []
    for other, (uses, modifies, returns_self, op, getter, returns_copy) in plans.items():
        if other == method or not op:
            continue
        # Never guess setters unrelated to this call's preconditions.
        if not returns_copy and reads & modifies and (returns_self or "function" in op):
            configs.append([op])
        if (fluent and writes & uses and not modifies and not returns_self) or (not fluent and getter in writes):
            observations.append([op])
    if fluent or clone:
        for field in sorted(writes):
            if not field.startswith("_") and field not in plans:
                observations.append([{"property": field}])
    if len(configs) < 3:
        setups = sequence_configs(helpers[method], writers, helpers)
        configs.extend(itertools.islice(setups, 3 - len(configs)))
    if not configs and not observations:
        return
    # Observe the edited method as well as configured paths. Setup is
    # included in every replay and each probe starts from a new instance.
    setups = configs[:3] + ([[]] if observations else [])
    tails = observations[:2] or [[]]
    # Rotate among argument tuples before trying another observation of
    # the same input. Each setup gets a turn with each selected tuple.
    calls = [call for call in inputs if call["source"] == "generated"]
    remaining = 48
    for offset in range(len(tails)):
        for index, call in enumerate(calls):
            for prepare in setups:
                # Never interpret a generated record as a typed descriptor.
                if call.get("typed") and any(op.get("args") for op in prepare):
                    continue
                then = tails[(index + offset) % len(tails)]
                if then and not (fluent or clone):
                    yield dict(call, prepare=prepare, observe=then[0])
                else:
                    yield dict(call, prepare=prepare, then=then)
                remaining -= 1
                if not remaining:
                    return
