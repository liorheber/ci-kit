# Embedded with python.py. Resolve a few ordinary references statically.
# A path starts at a parameter. Strings are object keys, None is the first
# array element and an integer points to another path supplying a key.


def _record_tree(values, keys):
    """Materialize all selected paths together or reject conflicting shapes."""
    roots = {}
    for path, value in values.items():
        obj = roots
        for i, part in enumerate(path):
            if type(part) is int:
                part = values[keys[part]]
                if type(part) is not str:
                    return None
            if not isinstance(obj, (dict, list)) or (part is None) != isinstance(obj, list):
                return None
            key = 0 if part is None else part
            if i + 1 == len(path):
                if isinstance(obj, dict) and key in obj:
                    return None
                obj[key] = value
                break
            if isinstance(obj, dict):
                obj.setdefault(key, None)
            if obj[key] is None:
                obj[key] = [None] if path[i + 1] is None else {}
            obj = obj[key]
    return roots


def structured_probes(fn, params, lines, constants):
    """Coordinate fields across parameters, aliases and one-row loops."""
    refs = {p.arg: (p.arg,) for p in params}
    fields, keys, comparisons = {}, [], []

    def resolve(node, depth=0):
        if depth > 6:
            return
        if isinstance(node, ast.Name):
            return refs.get(node.id)
        if isinstance(node, ast.Subscript):
            parent, index = node.value, node.slice
        elif (isinstance(node, ast.Call) and getattr(node.func, "attr", None) == "get"
              and 1 <= len(node.args) <= 2):
            parent, index = node.func.value, node.args[0]
        else:
            return
        root = resolve(parent, depth + 1)
        if not root or len(root) >= 7:
            return
        if isinstance(index, ast.Constant) and type(index.value) is int and index.value == 0:
            return root + (None,)
        key = resolve(index, depth + 1)
        if key:
            if key not in keys:
                if len(keys) >= 8:
                    return
                keys.append(key)
            fields[key] = "a"
            return root + (keys.index(key),)
        value = scalar(index, constants)
        if type(value) is str:
            return root + (value,)

    # Traverse in source order. Nested definitions bind their own names.
    # An alias is only a hint, never evidence that a branch was executed.
    stack = [iter(fn.body)]
    remaining = 512
    while stack and remaining:
        node = next(stack[-1], None)
        if node is None:
            stack.pop()
            continue
        remaining -= 1
        if len(fields) > 32 or len(comparisons) > 24:
            return
        if isinstance(node, (*FUNCTIONS, ast.ClassDef, ast.Lambda)):
            continue
        stack.append(ast.iter_child_nodes(node))
        if isinstance(node, (ast.Assign, ast.AnnAssign, ast.For)):
            targets = node.targets[:4] if isinstance(node, ast.Assign) else [node.target]
            if isinstance(node, ast.For):
                root = resolve(node.iter)
                path = root + (None,) if root and len(root) < 7 else None
            else:
                path = resolve(node.value)
            for target in targets:
                if isinstance(target, ast.Name):
                    refs[target.id] = path
        elif isinstance(node, (ast.Call, ast.Subscript)):
            path = resolve(node)
            if path:
                fields.setdefault(path, 1)
        elif isinstance(node, ast.Compare) and len(node.ops) == 1:
            left, right = node.left, node.comparators[0]
            a, b = resolve(left), resolve(right)
            if not a:
                left, right, a, b = right, left, b, a
            if not a:
                continue
            fields.setdefault(a, 1)
            if b:
                fields.setdefault(b, 1)
                comparisons.append((node.lineno, a, b, None))
            else:
                bound = next(thresholds(right, constants), None)
                if bound is not None:
                    comparisons.append((node.lineno, a, None, bound))

    # Single-argument constant object lookups already have a dedicated
    # generator. Keep the extra budget for relationships and nested arrays.
    if not keys and not any(None in p and len(p) > 2 for p in fields):
        if len({p[0] for p in fields}) < 2 or not any(len(p) > 1 for p in fields):
            return
    parents = {p[:i] for p in fields for i in range(1, len(p))}
    if any(key in parents for key in keys):
        return
    base = {p: v for p, v in fields.items() if p not in parents}
    comparisons = [(n, a, b, v) for n, a, b, v in comparisons if a in base and (not b or b in base)]
    if not comparisons:
        return
    comparisons.sort(key=lambda item: item[0] not in lines)
    # Keep other guards satisfied while probing one predicate. A literal
    # on either side also guides comparisons between two fields.
    literals = {}
    for _, a, b, value in comparisons:
        if not b:
            literals.setdefault(a, value)
    base.update(literals)
    for _, a, b, _ in comparisons:
        if b:
            base[a] = base[b] = literals.get(a, literals.get(b, base[b]))

    def candidates():
        yield base
        for _, a, b, value in comparisons:
            pivot = base[b] if b else value
            yield {**base, a: pivot}
            if type(pivot) in (int, float):
                for offset in (1, -1):
                    # Keep equality while stepping beyond a strict guard.
                    if b and (a in literals or b in literals):
                        yield {**base, a: pivot + offset, b: pivot + offset}
                    yield {**base, a: pivot + offset}
            elif type(pivot) is bool:
                yield {**base, a: not pivot}
            elif type(pivot) is str:
                yield {**base, a: pivot + "a"}

    seen = set()
    for values in candidates():
        chosen = _record_tree(values, keys)
        if chosen:
            key = encode(chosen)
            if len(key) <= 4096 and key not in seen:
                seen.add(key)
                yield chosen
                if len(seen) >= 8:
                    return
