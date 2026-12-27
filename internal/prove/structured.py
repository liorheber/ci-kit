# Embedded with python.py. Resolve a few ordinary references statically.
# A path starts at a parameter. Strings are object keys, (i,) is an array
# index and a bare integer points to another path supplying a string key.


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
            indexed = isinstance(part, tuple)
            if not isinstance(obj, (dict, list)) or indexed != isinstance(obj, list):
                return None
            key = part[0] if indexed else part
            if indexed and key >= len(obj):
                obj.extend([None] * (key + 1 - len(obj)))
            if i + 1 == len(path):
                if (indexed and obj[key] is not None) or (not indexed and key in obj):
                    return None
                obj[key] = value
                break
            if isinstance(obj, dict):
                obj.setdefault(key, None)
            if obj[key] is None:
                obj[key] = [] if isinstance(path[i + 1], tuple) else {}
            obj = obj[key]
    return roots


def structured_probes(fn, params, lines, constants, stored=None, helpers=None):
    """Coordinate fields across parameters, aliases and one-row loops."""
    refs = {p.arg: (p.arg,) for p in params}
    receiver = params[0].arg if stored else None
    if receiver:
        refs.pop(receiver)
    fields, keys, comparisons, memberships = {}, [], [], []
    aliased = False
    uses_text = False

    def resolve(node, depth=0):
        nonlocal aliased
        if depth > 6:
            return
        if (receiver and isinstance(node, ast.Attribute)
                and getattr(node.value, "id", None) == receiver):
            return stored.get(node.attr)
        if isinstance(node, ast.Name):
            path = refs.get(node.id)
            if path and len(path) > 1:
                aliased = True
            return path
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
        if (isinstance(node, ast.Subscript) and isinstance(index, ast.Constant)
                and type(index.value) is int and 0 <= index.value < 8):
            return root + ((index.value,),)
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
    def comprehension(expr):
        # Comprehensions evaluate the iterables and guards before the
        # element expression. A target may shadow an outer binding.
        outer = refs.copy()
        for clause in expr.generators:
            yield clause.iter
            if isinstance(clause.target, ast.Name):
                root = resolve(clause.iter)
                refs[clause.target.id] = root + ((0,),) if root and len(root) < 7 else None
            yield from clause.ifs
        if isinstance(expr, ast.DictComp):
            yield expr.key
            yield expr.value
        else:
            yield expr.elt
        refs.clear()
        refs.update(outer)

    # Follow one direct call on the same instance, binding the caller's
    # paths to the helper's parameters. A new scope keeps aliases local.
    def visit_helper(call, helper):
        nonlocal refs, receiver, helpers
        pos = helper.args.posonlyargs + helper.args.args
        if not pos or helper.decorator_list or len(pos) > 24 or len(call.keywords) > 24:
            return
        outer = refs, receiver, helpers
        bound = {p.arg: resolve(arg) for p, arg in zip(pos[1:], call.args)}
        bound.update({kw.arg: resolve(kw.value) for kw in call.keywords if kw.arg})
        refs, receiver, helpers = bound, pos[0].arg, None
        yield from helper.body
        refs, receiver, helpers = outer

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
        if isinstance(node, (ast.ListComp, ast.SetComp, ast.DictComp, ast.GeneratorExp)):
            stack.append(comprehension(node))
            continue
        if (helpers and isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute)
                and getattr(node.func.value, "id", None) == receiver and node.func.attr in helpers):
            stack.append(visit_helper(node, helpers[node.func.attr]))
        stack.append(ast.iter_child_nodes(node))
        if isinstance(node, (ast.Assign, ast.AnnAssign, ast.For)):
            targets = node.targets[:4] if isinstance(node, ast.Assign) else [node.target]
            if isinstance(node, ast.For):
                root = resolve(node.iter)
                path = root + ((0,),) if root and len(root) < 7 else None
            else:
                path = resolve(node.value)
            for target in targets:
                if isinstance(target, ast.Name):
                    refs[target.id] = path
        elif (isinstance(node, ast.Attribute) and not node.attr.startswith("_")
              and hasattr(str, node.attr) and not hasattr(list, node.attr)):
            path = resolve(node.value)
            if path and len(path) > 1:
                uses_text = True
                fields[path] = "a"
        elif isinstance(node, (ast.Call, ast.Subscript)):
            path = resolve(node)
            if path:
                fields.setdefault(path, 1)
        elif isinstance(node, ast.Compare) and len(node.ops) == 1:
            left, right = node.left, node.comparators[0]
            a, b = resolve(left), resolve(right)
            if b and not a and isinstance(node.ops[0], (ast.In, ast.NotIn)):
                key = scalar(left, constants)
                if type(key) is str and len(b) < 7 and len(memberships) < 12:
                    memberships.append((b, key))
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

    # Treat membership as a required key only if a sibling lookup implies
    # an object. The same syntax can also test a substring or a list item.
    objects = {p[:i] for p in fields for i in range(1, len(p)) if not isinstance(p[i], tuple)}
    required = False
    for parent, key in memberships:
        if parent in objects and len(fields) < 32:
            fields.setdefault(parent + (key,), 1)
            required = True

    # records() handles direct single-argument object lookups, but cannot
    # connect a nested assignment to a later comparison through its alias.
    indexed = any(len(p) > 2 and any(isinstance(x, tuple) for x in p) for p in fields)
    if not (stored or keys or uses_text or (aliased and objects) or required or indexed):
        if len({p[0] for p in fields}) < 2 or not any(len(p) > 1 for p in fields):
            return
    parents = {p[:i] for p in fields for i in range(1, len(p))}
    if any(key in parents for key in keys):
        return
    base = {p: v for p, v in fields.items() if p not in parents}
    comparisons = [(n, a, b, v) for n, a, b, v in comparisons if a in base and (not b or b in base)]
    if not base:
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


def stored_inputs(cls, init, method, lines, constants):
    """Connect method reads to data passed to the real constructor."""
    if not isinstance(init, ast.FunctionDef):
        return
    pos = init.args.posonlyargs + init.args.args
    args = method.args.posonlyargs + method.args.args
    if not pos or not args or len(pos) > 25 or len(args) > 25:
        return
    required = pos[1:len(pos) - len(init.args.defaults)]
    required += [p for p, d in zip(init.args.kwonlyargs, init.args.kw_defaults) if d is None]
    names = {p.arg for p in required}
    # A dot cannot occur in an identifier. Keep identically named method
    # and constructor parameters in separate namespaces.
    stored = {}
    for stmt in init.body[:128]:
        if isinstance(stmt, ast.Assign) and len(stmt.targets) == 1:
            target = stmt.targets[0]
        elif isinstance(stmt, ast.AnnAssign):
            target = stmt.target
        else:
            continue
        if isinstance(target, ast.Attribute) and getattr(target.value, "id", None) == pos[0].arg:
            stored.pop(target.attr, None)
            if getattr(stmt.value, "id", None) in names:
                stored[target.attr] = ("." + stmt.value.id,)
    if not stored:
        return
    helpers = {f.name: f for f in cls.body[:128] if isinstance(f, FUNCTIONS) and f is not method}
    shapes = structured_probes(method, args + method.args.kwonlyargs, lines, constants, stored, helpers)
    seeds = None
    for shape in shapes:
        if not any(k.startswith(".") for k in shape):
            continue
        if not seeds:
            seeds = [next(probes(fn, True, lines, constants), None) for fn in (init, method)]
            if not all(seeds):
                return
        def fill(seed, params, prefix):
            values, kwargs = seed
            actual = [shape.get(prefix + p.arg, v) for p, v in zip(params[1:], values)]
            return actual, {k: shape.get(prefix + k, v) for k, v in kwargs.items()}
        values, kw = fill(seeds[0], pos, ".")
        actual, keys = fill(seeds[1], args, "")
        call = dict(args=[dict(args=values, kwargs=kw), *actual], kwargs=keys, source="generated")
        if len(encode(call)) <= 4096:
            yield call
