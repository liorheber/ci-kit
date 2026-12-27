# Embedded alongside python.py. This is input selection only. Runtime results,
# never satisfiability guesses, determine whether a change is reported.


def _linear(node, terms, constants, depth=0):
    """Reduce integer expressions to (argument, multiplier, offset)."""
    if depth > 10:
        return None
    if isinstance(node, ast.Name) and node.id in terms:
        return terms[node.id]
    if isinstance(node, ast.UnaryOp) and isinstance(node.op, ast.USub):
        term = _linear(node.operand, terms, constants, depth + 1)
        if term:
            return term[0], -term[1], -term[2]
    if isinstance(node, ast.BinOp) and isinstance(node.op, (ast.Add, ast.Sub, ast.Mult)):
        a = _linear(node.left, terms, constants, depth + 1)
        b = _linear(node.right, terms, constants, depth + 1)
        if not a or not b or a[0] and b[0] and a[0] != b[0]:
            return None
        if isinstance(node.op, ast.Mult):
            if a[1] and b[1]:
                return None
            scale, offset = a[1] * b[2] + b[1] * a[2], a[2] * b[2]
        else:
            sign = 1 if isinstance(node.op, ast.Add) else -1
            scale, offset = a[1] + sign * b[1], a[2] + sign * b[2]
        if max(scale.bit_length(), offset.bit_length()) <= 128:
            return a[0] or b[0], scale, offset
        return None
    value = scalar(node, constants)
    if type(value) is int:
        return None, 0, value
    return None


def _string_param(node):
    for _ in range(4):
        if isinstance(node, ast.Name):
            return node.id
        if not (isinstance(node, ast.Call) and not node.args and isinstance(node.func, ast.Attribute)
                and node.func.attr in ("lower", "upper", "casefold", "strip", "lstrip", "rstrip")):
            break
        node = node.func.value
    return None


def _branch_values(fn, body, params, constants):
    from collections import defaultdict

    values, lengths = defaultdict(list), defaultdict(list)
    starts, ends, contains = {}, {}, {}

    # Keep the linear form across ordinary local assignments. Stop at
    # reassignments rather than guessing which control-flow path was taken.
    terms = {name: (name, 1, 0) for name in params}
    for stmt in fn.body[:64]:
        if isinstance(stmt, ast.Assign) and len(stmt.targets) == 1 and isinstance(stmt.targets[0], ast.Name):
            name = stmt.targets[0].id
            terms[name] = None if name in terms else _linear(stmt.value, terms, constants)

    def comparison(left, right, op, reversed_order):
        value = scalar(right, constants)
        name = _string_param(left)
        if isinstance(op, (ast.In, ast.NotIn)):
            if name and not reversed_order:
                values[name].extend(thresholds(right, constants))
            if name and reversed_order and type(value) is str:
                contains.setdefault(name, value)
            return
        if name and type(value) in (str, bool, float):
            values[name].append(value)
        if value is None:
            other = _linear(right, terms, constants)
            if other and other[0] is None:
                value = other[2]
        if type(value) is not int:
            return
        if (isinstance(left, ast.Call) and getattr(left.func, "id", None) == "len"
                and len(left.args) == 1 and 0 <= value <= 256):
            bucket = lengths[_string_param(left.args[0])]
            boundary = value
        else:
            term = _linear(left, terms, constants)
            if not term or not term[0] or not term[1]:
                return
            name, scale, offset = term
            # Integer division preserves large exact boundaries such as 2**53+1.
            boundary = (value - offset) // scale
            reversed_order ^= scale < 0
            bucket = values[name]
        # Prefer a value inside a strict comparison for the joint example.
        direction = 1 if isinstance(op, ast.Gt) else -1 if isinstance(op, ast.Lt) else 0
        if reversed_order:
            direction *= -1
        if direction:
            bucket.append(boundary + direction)
        bucket.extend([boundary, boundary + 1, boundary - 1])

    for item in body:
        if isinstance(item, ast.BoolOp) and isinstance(item.op, ast.And):
            for condition in item.values[:12]:
                positive = not (isinstance(condition, ast.UnaryOp) and isinstance(condition.op, ast.Not))
                name = getattr(condition if positive else condition.operand, "id", None)
                if name in params and getattr(params[name].annotation, "id", "") == "bool":
                    values[name].extend((positive, not positive))
        if isinstance(item, ast.Compare):
            left = item.left
            for op, right in zip(item.ops[:6], item.comparators):
                comparison(left, right, op, False)
                comparison(right, left, op, True)
                left = right
        if isinstance(item, ast.Call) and isinstance(item.func, ast.Attribute) and item.args:
            field = {"startswith": starts, "endswith": ends}.get(item.func.attr)
            if field is not None:
                for choice in thresholds(item.args[0], constants):
                    if type(choice) is str:
                        field.setdefault(_string_param(item.func.value), choice)
                        break

    for name, param in params.items():
        prefix, suffix = starts.get(name, ""), ends.get(name, "")
        middle = contains.get(name, "")
        sizes = lengths.get(name, [])[:24]
        if prefix or suffix or middle or sizes:
            kind = hints(param, body, None)
            for size in sizes + [len(prefix + middle + suffix), len(prefix + middle + suffix) + 1]:
                if not 0 <= size <= 256:
                    continue
                if kind == "list":
                    token = "a" if param.annotation and "[str]" in ast.unparse(param.annotation) else 1
                    values[name].append([token] * size)
                else:
                    room = size - len(prefix + middle + suffix)
                    if room >= 0:
                        values[name].append(prefix + middle + "a" * room + suffix)
        if values[name]:
            yield name, list({encode(v): v for v in values[name]}.values())[:12]


def branch_probes(fn, method, lines, constants):
    """Seed compound guards with coordinated arguments before general probes."""
    pos = fn.args.posonlyargs + fn.args.args
    if method and not any(getattr(d, "id", "") == "staticmethod" for d in fn.decorator_list):
        pos = pos[1:]
    args = pos + fn.args.kwonlyargs
    if not 1 <= len(args) <= 24:
        return
    body = sorted(itertools.islice(ast.walk(fn), 1024), key=lambda n: getattr(n, "lineno", 0) not in lines)
    params = {arg.arg: arg for arg in args}
    options = dict(_branch_values(fn, body, params, constants))
    if not options:
        return
    required = max(0, len(pos) - len(fn.args.defaults))
    defaults = [None] * required + fn.args.defaults + fn.args.kw_defaults
    # Leave unused optional arguments out so changes to defaults stay observable.
    last = max([required] + [i + 1 for i, arg in enumerate(pos) if arg.arg in options])
    for i, arg in enumerate(args):
        if arg.arg in options or (i >= last and defaults[i] is not None):
            continue
        if defaults[i] is not None:
            try:
                options[arg.arg] = [literal(defaults[i])]
                continue
            except (TypeError, ValueError, RecursionError):
                return
        choices = domain(arg, body, None, constants)
        if not choices:
            return
        options[arg.arg] = choices[:1]

    def variants():
        base = {k: choices[0] for k, choices in options.items()}
        yield base
        for i in range(1, max(map(len, options.values()))):
            # Try one guard at a time and also vary coordinated predicates.
            together = base.copy()
            for k, choices in options.items():
                if i < len(choices):
                    together[k] = choices[i]
                    yield {**base, k: choices[i]}
            yield together

    seen = set()
    for picked in variants():
        call = ([picked[arg.arg] for arg in pos[:last]],
                {arg.arg: picked[arg.arg] for arg in fn.args.kwonlyargs if arg.arg in picked})
        key = encode(call)
        if key not in seen and len(key) <= 4096:
            seen.add(key)
            yield call
            if len(seen) >= 16:
                return
