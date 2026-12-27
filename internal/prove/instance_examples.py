"""Extract literal operations on a local instance without running test code."""


def _test_arguments(call):
    if len(call.args) + len(call.keywords) > 24 or any(not k.arg for k in call.keywords):
        raise ValueError
    result = dict(args=[literal(arg) for arg in call.args],
                  kwargs={kw.arg: literal(kw.value) for kw in call.keywords})
    if len(encode(result)) > 2048:
        raise ValueError
    return result


def _test_member(statement, receiver):
    # Stop at the first branch, name escape, reassignment, or dynamic argument.
    if isinstance(statement, ast.Expr):
        expr = statement.value
    elif isinstance(statement, ast.Assert):
        expr = statement.test
        if isinstance(expr, ast.Compare):
            expr = expr.left
    else:
        return
    call = isinstance(expr, ast.Call)
    member = expr.func if call else expr
    if not (isinstance(member, ast.Attribute) and isinstance(member.value, ast.Name)
            and member.value.id == receiver and not member.attr.startswith("_")):
        return
    return member.attr, _test_arguments(expr) if call else None


def _instance_examples(body, index, binding, init, owner, methods):
    constructor = _test_arguments(init)
    explicit = constructor["args"] or constructor["kwargs"] or owner.endswith("()")
    prefix = owner.removesuffix("()") + ("()." if explicit else ".")
    steps = []
    for offset, line in enumerate(body[index + 1:index + 6], index + 1):
        operation = _test_member(line, binding)
        if not operation:
            break
        member, params = operation
        name = owner + "." + member
        if name in methods:
            fn, _ = methods[name]
            is_property = any(getattr(d, "id", "") == "property" for d in fn.decorator_list)
            if (params is None) != is_property:
                break
        args = (params or {}).get("args", [])
        step = dict(function=prefix + member, args=[constructor, *args] if explicit else args,
                    kwargs=(params or {}).get("kwargs", {}))
        if name in methods:
            probe = dict(source="test", setup=steps.copy(), args=step["args"], kwargs=step["kwargs"])
            # A setter returning None can be observed by the next assertion.
            # Do not incorporate the expected value on the right hand side.
            if params is not None and offset + 1 < len(body) and isinstance(body[offset + 1], ast.Assert):
                check = _test_member(body[offset + 1], binding)
                if check and check[1] is None:
                    probe["observe"] = dict(property=check[0])
                elif check and not check[1]["args"] and not check[1]["kwargs"]:
                    probe["observe"] = dict(function=check[0], args=[])
            if len(encode(probe)) <= 4096:
                yield step["function"], probe
        if params is None or isinstance(line, ast.Assert):
            break
        steps.append(step)


def instance_examples(path, tree, module, methods):
    owners = {name.split(".")[0] for name in methods if "." in name}
    if not owners:
        return
    # Resolve module imports separately from test-local scopes. Ignore names
    # that could refer to a fixture or local replacement for an imported class.
    imports = [n for n in tree.body if isinstance(n, (ast.Import, ast.ImportFrom))]

    def bindings(scope):
        return {alias.removesuffix("()"): owner
                for alias, owner in import_aliases(path, scope, module, sorted(owners))}

    aliases = bindings(ast.Module(body=imports, type_ignores=[]))
    globals_shadowed = {n.id for stmt in tree.body if isinstance(stmt, (ast.Assign, ast.AnnAssign))
                        for n in ast.walk(stmt) if isinstance(n, ast.Name) and isinstance(n.ctx, ast.Store)}
    globals_shadowed.update(n.name for n in tree.body if isinstance(n, (*FUNCTIONS, ast.ClassDef)))
    for fn in itertools.islice((n for n in ast.walk(tree) if isinstance(n, ast.FunctionDef)
                                and n.name.startswith("test")), 128):
        body = fn.body[:128]
        constructors = aliases.copy()
        shadowed = globals_shadowed | {n.arg for n in ast.walk(fn.args) if isinstance(n, ast.arg)}
        for i, node in enumerate(body):
            if isinstance(node, (ast.Import, ast.ImportFrom)):
                for imported in node.names:
                    local = imported.asname or imported.name.split(".")[0]
                    constructors = {k: v for k, v in constructors.items() if k.split(".")[0] != local}
                constructors.update(bindings(node))
                continue
            if (isinstance(node, ast.Assign) and len(node.targets) == 1
                    and isinstance(node.targets[0], ast.Name) and isinstance(node.value, ast.Call)):
                ctor = ast.unparse(node.value.func)
                owner = constructors.get(ctor)
                if owner and ctor.split(".")[0] not in shadowed:
                    try:
                        yield from _instance_examples(body, i, node.targets[0].id, node.value, owner, methods)
                    except (ValueError, TypeError, RecursionError, OverflowError):
                        pass
            shadowed.update(n.id for n in ast.walk(node) if isinstance(n, ast.Name) and isinstance(n.ctx, ast.Store))
