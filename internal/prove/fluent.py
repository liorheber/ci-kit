"""Derive receiver configuration and observations from the class syntax.

Keep generated calls on public members and leave explicit examples unchanged.
No project objects are created during discovery.
"""


def method_effects(fn):
    positional = fn.args.posonlyargs + fn.args.args
    if not positional or fn.name.startswith("_"):
        return None
    decorators = [getattr(d, "id", "") for d in fn.decorator_list]
    if decorators not in ([], ["property"]):
        return None
    receiver = positional[0].arg
    reads, writes = set(), set()
    fluent = False
    for node in itertools.islice(ast.walk(fn), 1500):
        if isinstance(node, ast.Return) and isinstance(node.value, ast.Name) and node.value.id == receiver:
            fluent = True
        if not isinstance(node, ast.Attribute) or not isinstance(node.value, ast.Name) or node.value.id != receiver:
            continue
        if isinstance(node.ctx, ast.Load):
            reads.add(node.attr)
        elif isinstance(node.ctx, ast.Store):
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
    return reads, writes, fluent, operation, getter


def method_plans(cls):
    plans = {}
    for fn in cls.body:
        if isinstance(fn, FUNCTIONS):
            effects = method_effects(fn)
            if effects:
                plans[fn.name] = effects
        if len(plans) == 128:
            break
    return plans


def stateful_inputs(method, plans, inputs):
    if method not in plans:
        return
    reads, writes, fluent, _, _ = plans[method]
    configs, observations = [], []
    for other, (uses, modifies, returns_self, op, getter) in plans.items():
        if other == method or not op:
            continue
        # Never guess setters unrelated to this call's preconditions.
        if reads & modifies and (returns_self or "function" in op):
            configs.append([op])
        if (fluent and writes & uses and not modifies and not returns_self) or (not fluent and getter in writes):
            observations.append([op])
    if fluent:
        for field in sorted(writes):
            if not field.startswith("_") and field not in plans:
                observations.append([{"property": field}])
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
                then = tails[(index + offset) % len(tails)]
                if then and not fluent:
                    yield dict(call, prepare=prepare, observe=then[0])
                else:
                    yield dict(call, prepare=prepare, then=then)
                remaining -= 1
                if not remaining:
                    return
