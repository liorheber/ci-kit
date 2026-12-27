"""Offline object probes based on static type evidence in the changed module."""


def object_examples(fn, method, lines, constants, owners):
    positional = fn.args.posonlyargs + fn.args.args
    if method and not any(getattr(d, "id", "") == "staticmethod" for d in fn.decorator_list):
        positional = positional[1:]
    params = positional + fn.args.kwonlyargs
    if not params or len(params) > 24:
        return
    body = list(itertools.islice(ast.walk(fn), 640))
    guards = {}
    for node in body:
        if (isinstance(node, ast.Call) and getattr(node.func, "id", "") == "isinstance"
                and len(node.args) == 2 and isinstance(node.args[0], ast.Name)):
            guards.setdefault(node.args[0].id, ast.unparse(node.args[1]))

    def variants(param):
        hint = param.annotation
        name = hint.value if isinstance(hint, ast.Constant) and type(hint.value) is str else (
            ast.unparse(hint) if hint else guards.get(param.arg, ""))
        if name.startswith("ast.") and name.count(".") == 1:
            cls = vars(ast).get(name[4:])
            if isinstance(cls, type) and issubclass(cls, ast.AST):
                kinds = dict.fromkeys(type(n).__name__ for n in syntax_nodes() if isinstance(n, cls))
                return [{"$ast": k} for k in list(kinds)[:8]]
        cls = owners.get(name)
        if not cls or name.startswith("_") or cls.bases or cls.keywords:
            return
        # Only use a generated dataclass constructor. Never evaluate annotations
        # or default expressions during discovery, or construct arbitrary names.
        init = initializer(cls)
        if not isinstance(init, ast.Lambda) or len(init.args.kwonlyargs) > 12:
            return
        if any(isinstance(n, FUNCTIONS) and n.name == "__post_init__" for n in cls.body):
            return
        fields = {field.arg for field in init.args.kwonlyargs}
        if any(k.startswith("_") for k in fields):
            return
        for field in cls.body:
            if isinstance(field, ast.AnnAssign) and isinstance(field.value, ast.Call):
                if any(k.arg == "repr" and getattr(k.value, "value", None) is False for k in field.value.keywords):
                    return
        # Keep other fields valid while straddling a predicate on one member.
        seed = next(probes(init, True, lines, constants), None)
        if not seed:
            return
        cases = [seed[1]]
        for expr in body:
            if not isinstance(expr, ast.Compare) or len(expr.ops) != 1:
                continue
            lhs, rhs = expr.left, expr.comparators[0]
            for member, other in ((lhs, rhs), (rhs, lhs)):
                if (not isinstance(member, ast.Attribute) or member.attr not in fields
                        or getattr(member.value, "id", "") != param.arg):
                    continue
                pivot = scalar(other, constants)
                if type(pivot) in (str, int, float, bool):
                    values = [pivot]
                    if type(pivot) in (int, float):
                        values += [pivot-1, pivot+1]
                    cases.extend({**seed[1], member.attr: v} for v in values)
            if len(cases) >= 8:
                break
        cases.extend(kw for _, kw in itertools.islice(probes(init, True, lines, constants), 1, 6))
        return [{"$new": name, "kwargs": {k: wrap(v) for k, v in case.items()}} for case in cases[:12]]

    def wrap(value):
        return {"$literal": value} if type(value) in (dict, list) else value

    choices = {p.arg: values for p in params if (values := variants(p))}
    if not choices:
        return
    seeds = list(itertools.islice(probes(fn, method, lines, constants), 4))
    if not seeds:
        return
    # Hold the other parameters steady first. A second pass varies them too.
    for rotate in (False, True):
        for i in range(max(map(len, choices.values()))):
            args, kw = seeds[i % len(seeds) if rotate else 0]
            def pick(name, value):
                options = choices.get(name)
                return options[i % len(options)] if options else wrap(value)
            yield ([pick(p.arg, v) for p, v in zip(positional, args)],
                   {key: pick(key, v) for key, v in kw.items()})


def stable_record(value, depth, remaining):
    """Only direct, public data slots. No iteration or attribute hooks."""
    cls = type(value)
    if type(cls) is not type:
        raise TypeError
    mro = cls.__mro__
    fields = {}
    unset = []
    for base in reversed(mro[:-1]):
        namespace = vars(base)
        slots = namespace.get("__slots__")
        if type(slots) is str:
            slots = (slots,)
        if (type(slots) not in (list, tuple) or len(slots) > 64 or "__dict__" in namespace
                or "__attrs_attrs__" in namespace or "__getattribute__" in namespace):
            raise TypeError
        declared = {k for k, item in namespace.items() if type(item) is types.MemberDescriptorType}
        for key in slots:
            if type(key) is not str:
                raise TypeError
            if key == "__weakref__":
                continue
            if (not key.isidentifier() or key.startswith("_") or key not in declared
                    or key in fields or key in unset or len(fields) + len(unset) >= 64):
                raise TypeError
            declared.remove(key)
            descriptor = namespace[key]
            if inspect.getattr_static(cls, key) is not descriptor:
                raise TypeError
            try:
                item = descriptor.__get__(value, cls)
            except AttributeError:
                unset.append(key)
            else:
                fields[key] = stable(item, depth + 1, remaining)
        if declared:
            raise TypeError
    if not fields:
        raise TypeError
    result = {"$slots": cls.__qualname__, "fields": fields}
    if unset:
        result["unset"] = sorted(unset)
    return result


def stable_sequence(value, depth, remaining):
    """Observe finite, sized sequences only when returning a result."""
    cls = type(value)
    if (remaining is None or type(cls) is not type
            or inspect.getattr_static(cls, "__getitem__", None) is None
            or inspect.getattr_static(cls, "__len__", None) is None
            or isinstance(value, collections.abc.Mapping)
            or inspect.getattr_static(cls, "keys", None) is not None):
        raise TypeError
    size = len(value)
    if size > remaining[0]:
        raise ValueError
    remaining[0] -= size
    items = [stable(value[i], depth + 1, remaining) for i in range(size)]
    if len(value) != size:
        raise ValueError
    # An empty mapping or a partial prefix must not be mistaken for a
    # sequence. Require the ordinary Python end-of-sequence signal.
    try:
        value[size]
    except IndexError:
        return {"$sequence": cls.__qualname__, "items": items}
    raise TypeError
