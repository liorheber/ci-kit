"""Opt-in Python fixture descriptors. Never interpret strings as source."""
import builtins


def public_name(name):
    if not isinstance(name, str) or not name.isidentifier() or name.startswith("_"):
        raise ValueError("expected a public identifier")
    return name


def fixture_type(module, name):
    # Only reference a type that is already in scope. Never load a module
    # specified by the input or walk object internals.
    if name in ("str", "bool", "int", "float", "bytes", "list", "dict", "set", "tuple", "object", "frozenset"):
        return getattr(builtins, name)
    if name in ("NoneType", "None"):
        return type(None)
    if name in ("date", "time", "datetime", "timedelta"):
        return getattr(datetime, name)
    if name == "Decimal":
        return decimal.Decimal
    value = module
    parts = name.split(".")
    if len(parts) > 4:
        raise ValueError
    for part in parts:
        value = vars(value)[public_name(part)]
    if not isinstance(value, type):
        raise TypeError
    return value


def project_type(cls):
    # Keep constructor and subclass descriptors inside the current checkout.
    # The directory is an execution boundary only in a disposable sandbox.
    if not isinstance(cls, type):
        raise TypeError
    source = getattr(sys.modules.get(cls.__module__), "__file__", None)
    if not source or not Path(source).resolve().is_relative_to(Path.cwd()):
        raise ValueError
    return cls


def fixture(module, value, depth=0, enums=None):
    if enums is None:
        enums = {}
    if depth > 16:
        raise ValueError

    def convert(x):
        return fixture(module, x, depth + 1, enums)

    if type(value) is list:
        return [convert(v) for v in value]
    if type(value) is not dict:
        return value
    tags = [k for k in value if k.startswith("$")]
    if not tags:
        return {k: convert(v) for k, v in value.items()}
    if len(tags) != 1:
        raise ValueError
    tag = tags[0]
    data = value[tag]
    if tag == "$new" and not set(value) - {tag, "args", "kwargs"}:
        args, kwargs = value.get("args", []), value.get("kwargs", {})
        if type(args) is not list or type(kwargs) is not dict:
            raise ValueError
        if isinstance(data, str):
            cls = project_type(fixture_type(module, data))
        elif type(data) is dict and ("$subclass" in data or "$class" in data):
            cls = convert(data)
        else:
            raise ValueError
        return cls(*convert(args), **convert(kwargs))
    if tag == "$enum" and not set(value) - {tag, "members", "member"}:
        name = public_name(data)
        members = value["members"]
        if not isinstance(members, dict) or not 1 <= len(members) <= 128:
            raise ValueError
        key = name, json.dumps(members)
        if key not in enums:
            enums[key] = enum.Enum(name, {public_name(k): convert(v) for k, v in members.items()})
        return enums[key][public_name(value["member"])] if "member" in value else enums[key]
    if tag == "$class" and not set(value) - {tag, "fields"}:
        fields = {public_name(k): convert(v) for k, v in value.get("fields", {}).items()}
        return type(public_name(data), (), fields)
    if tag == "$subclass" and not set(value) - {tag, "fields"}:
        fields = {public_name(k): convert(v) for k, v in value.get("fields", {}).items()}
        return type("ProveFixture", (project_type(fixture_type(module, data)),), fields)
    if len(value) != 1:
        raise ValueError
    if tag == "$type":
        return fixture_type(module, data)
    if tag in ("$datetime", "$time", "$date"):
        return getattr(datetime, tag[1:]).fromisoformat(data.replace("Z", "+00:00"))
    if tag == "$timedelta":
        return datetime.timedelta(**data)
    if tag == "$decimal":
        return decimal.Decimal(data)
    if tag == "$bytes":
        return bytes.fromhex(data)
    if tag in ("$tuple", "$set", "$frozenset") and type(data) is list:
        return getattr(builtins, tag[1:])(convert(data))
    if tag == "$literal":
        return data
    raise ValueError("invalid typed descriptor")


def follow_result(result, steps):
    for step in steps:
        if "property" in step:
            result = getattr(result, public_name(step["property"]))
        else:
            method = getattr(result, public_name(step["function"]))
            result = method(*step["args"], **step.get("kwargs", {}))
        if inspect.iscoroutine(result):
            import asyncio
            result = asyncio.run(result)
    return result


def argument_state(args, kwargs, steps, typed, prepare):
    # One opaque fixture must not hide mutations of neighboring values.
    opaque = False

    def snapshot(value, depth=0):
        nonlocal opaque
        if depth > 16:
            raise ValueError
        if type(value) is list:
            return [snapshot(v, depth + 1) for v in value]
        if type(value) is dict and all(type(k) is str for k in value):
            items = {k: snapshot(v, depth + 1) for k, v in value.items()}
            return {"$dict": sorted(items.items())} if any(k.startswith("$") for k in items) else items
        try:
            return stable(value, depth)
        except TypeError:
            if not typed:
                raise
            opaque = True
            return {"$opaque": True}

    state = {"args": snapshot(args), "kwargs": snapshot(kwargs)}
    if prepare:
        state["prepare"] = snapshot(prepare)
    if steps:
        state["then"] = snapshot(steps)
    return state, opaque


def typed_examples(fn, method, lines, constants):
    """Infer a small value domain only when an annotation or type test supports it."""
    pos = fn.args.posonlyargs + fn.args.args
    if method and not any(getattr(d, "id", "") == "staticmethod" for d in fn.decorator_list):
        pos = pos[1:]
    params = pos + fn.args.kwonlyargs
    if not params or len(params) > 24:
        return
    body = sorted(itertools.islice(ast.walk(fn), 1024), key=lambda n: getattr(n, "lineno", 0) not in lines)
    kinds = {}
    for p in params:
        annotation = ast.unparse(p.annotation) if p.annotation else ""
        leaf = annotation.split("[")[0].split(".")[-1]
        if leaf in ("type", "Type", "datetime", "date", "time", "timedelta", "Decimal", "bytes", "tuple", "Tuple"):
            kinds[p.arg] = leaf.lower()
    for node in body:
        if not isinstance(node, ast.Call) or not isinstance(node.func, ast.Name) or len(node.args) != 2:
            continue
        first, second = node.args
        if node.func.id == "issubclass" and isinstance(first, ast.Name):
            kinds.setdefault(first.id, "type")
        if node.func.id == "isinstance" and isinstance(first, ast.Name):
            leaf = ast.unparse(second).split(".")[-1]
            if leaf in ("type", "datetime", "date", "time", "timedelta", "Decimal", "bytes", "tuple"):
                kinds.setdefault(first.id, leaf.lower())
    if not any(p.arg in kinds for p in params):
        return
    samples = {
        "type": ["int", "str", "bool", "float", "bytes", "list", "dict", "tuple", "NoneType"],
        "date": ["2000-02-29", "1970-01-01", "2024-12-31"],
        "datetime": ["2000-02-29T23:59:59.999999", "1970-01-01T00:00:00Z", "2024-12-31T23:59:59-05:00"],
        "time": ["00:00:00", "12:30:00", "23:59:59.999999"],
        "timedelta": [{"seconds": 0}, {"microseconds": -1}, {"days": 1}],
        "decimal": ["0", "0.10", "-1.25", "1.005", "999.995"],
        "bytes": ["", "00", "ff", "610062", "c3a9"],
        "tuple": [[], [0], [1, 2], ["a", "b"]],
    }
    # Retain branch-guided values for the other arguments. Keep literal
    # dictionaries literal when another parameter enables descriptor decoding.
    seeds = list(itertools.islice(branch_probes(fn, method, lines, constants), 4))
    seeds.extend(itertools.islice(probes(fn, method, lines, constants), 5))
    for i in range(min(16, max(len(seeds), max(len(samples[k]) for k in kinds.values())))):
        if not seeds:
            break
        args, kw = seeds[i % len(seeds)]
        def pick(p, value):
            kind = kinds.get(p.arg)
            if not kind:
                return {"$literal": value} if isinstance(value, (list, dict)) else value
            domain = samples[kind]
            return {"$" + kind: domain[i % len(domain)]}
        yield ([pick(p, v) for p, v in zip(pos, args)],
               {p.arg: pick(p, kw[p.arg]) for p in fn.args.kwonlyargs if p.arg in kw})
