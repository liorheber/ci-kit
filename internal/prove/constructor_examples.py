"""Derive bounded, replayable receiver inputs without importing a project."""

# These declarations are only parsed. A fixture names a syntax kind and
# cannot supply source or request an arbitrary constructor.
_SYNTAX_EXAMPLE = """
import math
from collections import Counter
total: int = 1
if total:
    total += 1
else:
    total = -1
class Entry:
    def value(self, x=1):
        return self.count + x
async def fetch(client):
    return await client.get()
def collect(items):
    for item in items:
        yield item
    return (lambda x: x * 2, [i for i in items], {i for i in items},
            {i: i for i in items}, (i for i in items))
try:
    data = [1, 2, 3]
    result = data[1:] if len(data) > 1 else []
    assert result and total
except ValueError as err:
    raise RuntimeError() from err
"""


def syntax_nodes():
    # Parse afresh for every call. Even context and operator nodes can be
    # shared by the Python parser, so copy before handing one to project code.
    return ast.walk(ast.parse(_SYNTAX_EXAMPLE))


def syntax_fixture(kind):
    import copy
    if not isinstance(kind, str):
        raise ValueError
    for node in syntax_nodes():
        if type(node).__name__ == kind:
            return copy.deepcopy(node)
    raise ValueError


def _syntax_entries(owners, owner, param, body):
    # Only follow direct table lookups indexed by type(param). The class
    # body supplies admissible keys. Never evaluate the table's values.
    names = set()
    for sub in body:
        if not isinstance(sub, ast.Subscript):
            continue
        key = sub.slice
        if (isinstance(key, ast.Call) and getattr(key.func, "id", None) == "type"
                and len(key.args) == 1 and getattr(key.args[0], "id", None) == param):
            table = sub.value
            if isinstance(table, ast.Name) and "<module>" in owners:
                names.add(("<module>", table.id))
            if isinstance(table, ast.Attribute) and isinstance(table.value, ast.Name):
                cls = owner if table.value.id in ("self", "cls") else table.value.id
                if cls in owners:
                    names.add((cls, table.attr))
    if not names:
        return
    allowed = {type(n).__name__ for n in syntax_nodes()}
    modules = {"ast"}
    imports = {}
    if "<module>" in owners:
        for item in owners["<module>"].body[:256]:
            if isinstance(item, ast.Import):
                modules.update(a.asname or a.name for a in item.names if a.name == "ast")
            if isinstance(item, ast.ImportFrom) and item.module == "ast" and not item.level:
                imports.update({a.asname or a.name: a.name for a in item.names})
    for cls, table in sorted(names)[:4]:
        for node in owners[cls].body[:256]:
            if not (isinstance(node, ast.Assign) and len(node.targets) == 1
                    and getattr(node.targets[0], "id", None) == table and isinstance(node.value, ast.Dict)):
                continue
            for key, value in zip(node.value.keys[:128], node.value.values):
                if (isinstance(key, ast.Attribute) and getattr(key.value, "id", None) in modules
                        and key.attr in allowed):
                    yield key.attr, value
                elif isinstance(key, ast.Name) and imports.get(key.id) in allowed:
                    yield imports[key.id], value


def _receiver_inputs(owners, owner, init, lines, constants):
    if not isinstance(init, ast.FunctionDef):
        return
    params = (init.args.posonlyargs + init.args.args)[1:]
    if not params or len(params) > 24:
        return
    first = params[0].arg
    entries = _syntax_entries(owners, owner, first, itertools.islice(ast.walk(init), 1024))
    kinds = list(dict.fromkeys(kind for kind, _ in entries))[:16]
    # Class transforms often inspect the class namespace, then add methods.
    # Supply a fresh throwaway class instead of a live project class.
    needs_class = first in ("cls", "klass", "class_", "type_") and any(
        isinstance(n, ast.Attribute) and n.attr in ("__dict__", "__bases__", "__mro__")
        and getattr(n.value, "id", None) == first for n in itertools.islice(ast.walk(init), 1024))
    if not (kinds or needs_class):
        return
    base = next(probes(init, True, lines, constants), None)
    if not base or not base[0]:
        return
    args, kw = base
    def wrap(v):
        return {"$literal": v} if isinstance(v, (list, dict)) else v
    keywords = {k: wrap(v) for k, v in kw.items()}
    for kind in kinds:
        yield dict(args=[{"$ast": kind}, *map(wrap, args[1:])], kwargs=keywords)
    if needs_class:
        for value in (False, None, True):
            for second in (None, {}, []):
                tail = [second, *([value] * (len(args) - 2))] if len(args) > 1 else []
                yield dict(args=[{"$class": "Example"}, *map(wrap, tail)], kwargs=keywords)


def _method_syntax(method):
    # Identify node shapes by their public fields or a direct annotation.
    # Keep guesses local to classes with a confirmed syntax dispatch table.
    pos = (method.args.posonlyargs + method.args.args)[1:]
    if not pos or len(pos) > 4 or any(d is None for d in method.args.kw_defaults):
        return
    nodes = list(syntax_nodes())
    fields = {type(n).__name__: set(n._fields) for n in nodes}
    body = list(itertools.islice(ast.walk(method), 512))
    def choices(p):
        if (isinstance(p.annotation, ast.Attribute) and getattr(p.annotation.value, "id", None) == "ast"
                and p.annotation.attr in fields):
            return [p.annotation.attr]
        if p is pos[0]:
            # Dispatch tables often map a node's type name to a handler.
            # Match only kinds from our parsed examples, never arbitrary types.
            kind = method.name.removeprefix("visit_").casefold()
            named = [key for key in fields if key.casefold() == kind]
            if named:
                return named
        reads = {n.attr for n in body if isinstance(n, ast.Attribute)
                 and getattr(n.value, "id", None) == p.arg and not n.attr.startswith("_")}
        if reads:
            ranked = sorted(fields, key=lambda k: (-len(fields[k] & reads), len(fields[k]), k))
            return [k for k in ranked if fields[k] & reads][:4]
        return []
    domains = [choices(p) for p in pos]
    if not any(domains):
        return
    for i in range(max(map(len, domains))):
        yield [{"$ast": options[i % len(options)]} if options else None for options in domains]


def _stack_context(cls, method):
    """Recognize a public context manager that pushes and pops receiver state."""
    def reads(fn):
        positional = fn.args.posonlyargs + fn.args.args
        if not positional:
            return set()
        return {n.attr for n in itertools.islice(ast.walk(fn), 512)
                if isinstance(n, ast.Attribute) and isinstance(n.ctx, ast.Load)
                and getattr(n.value, "id", None) == positional[0].arg}

    if cls.name.startswith("_") or method.name.startswith("_"):
        return
    direct = reads(method)
    used = direct.copy()
    # A stack may be exposed through a property or helper on the same class.
    for helper in cls.body[:256]:
        if isinstance(helper, FUNCTIONS) and helper.name in direct:
            used.update(reads(helper))
    for fn in cls.body[:256]:
        if (not isinstance(fn, ast.FunctionDef) or fn is method or fn.name.startswith("_")
                or len(fn.decorator_list) != 1
                or _simple_ref(fn.decorator_list[0]) not in ("contextmanager", "contextlib.contextmanager")):
            continue
        pos = fn.args.posonlyargs + fn.args.args
        if not pos or len(pos) > 2 or None in fn.args.kw_defaults:
            continue
        pushed, popped = set(), set()
        factory = False
        for node in itertools.islice(ast.walk(fn), 256):
            if not isinstance(node, ast.Call):
                continue
            if len(pos) == 2 and getattr(node.func, "id", None) == pos[1].arg:
                factory = True
            if not isinstance(node.func, ast.Attribute):
                continue
            field = node.func.value
            if not (isinstance(field, ast.Attribute) and getattr(field.value, "id", None) == pos[0].arg):
                continue
            if node.func.attr == "append":
                pushed.add(field.attr)
            if node.func.attr == "pop":
                popped.add(field.attr)
        if pushed & popped & used:
            return fn.name, len(pos) > 1 and not fn.args.defaults, factory


def _context_lookup(init, receiver, manager):
    """Follow at most one local binding into a receiver's with statement."""
    assignments = {}
    for stmt in init.body[:128]:
        if isinstance(stmt, ast.With):
            for item in stmt.items[:8]:
                call = item.context_expr
                if (not isinstance(call, ast.Call) or len(call.args) != 1 or call.keywords
                        or _simple_ref(call.func) != receiver + "." + manager):
                    continue
                expr = call.args[0]
                return assignments.get(expr.id) if isinstance(expr, ast.Name) else expr
        if isinstance(stmt, ast.Assign) and len(stmt.targets) == 1:
            target = stmt.targets[0]
            if isinstance(target, ast.Name):
                assignments[target.id] = stmt.value if target.id not in assignments else None
            elif not isinstance(target, ast.Attribute):
                assignments.clear()
        elif not isinstance(stmt, (ast.Expr, ast.Pass)):
            assignments.clear()


def _context_factories(owners, owner, init, manager):
    """Select public local classes from a literal table without executing it."""
    if not isinstance(init, ast.FunctionDef):
        return {}
    pos = init.args.posonlyargs + init.args.args
    if len(pos) < 2:
        return {}
    expr = _context_lookup(init, pos[0].arg, manager)
    factories = {}
    for kind, value in _syntax_entries(owners, owner, pos[1].arg, [expr]):
        name = getattr(value, "id", "")
        # Reject ambiguous entries and names resolved specially by $type.
        if (kind in factories or name not in owners or name.startswith("_") or name in vars(builtins)
                or name in ("NoneType", "date", "time", "datetime", "timedelta", "Decimal")):
            factories[kind] = None
        else:
            factories[kind] = name
    return factories


def receiver_examples(owners, owner, init, method, lines, constants):
    if owner not in owners:
        return
    yield from stored_inputs(owners[owner], init, method, lines, constants)
    receivers = list(_receiver_inputs(owners, owner, init, lines, constants))
    seen = {encode(receiver) for receiver in receivers}
    receivers.extend(r for r in dispatch_receivers(owners, owner, init, lines, constants)
                     if encode(r) not in seen)
    context = _stack_context(owners[owner], method)
    if context:
        name, needs_argument, factory = context
        if needs_argument and factory:
            factories = _context_factories(owners, owner, init, name)
            if not any(factories.values()):
                context = None
    if not receivers:
        if not context:
            return
        for args, kw in itertools.islice(probes(init, True, lines, constants), 4):
            receivers.append(dict(args=[{"$literal": v} for v in args],
                                  kwargs={k: {"$literal": v} for k, v in kw.items()}))
        if not receivers:
            return
    calls = []
    if receivers[0]["args"] and isinstance(receivers[0]["args"][0], dict) and "$ast" in receivers[0]["args"][0]:
        calls.extend((args, {}) for args in _method_syntax(method))
    for args, kw in itertools.islice(probes(method, True, lines, constants), 6):
        calls.append(([{"$literal": v} for v in args], {k: {"$literal": v} for k, v in kw.items()}))
    # Rotate argument choices across receivers before repeating a pair.
    for offset in range(len(calls)):
        for i, receiver in enumerate(receivers):
            args, kw = calls[(i + offset) % len(calls)]
            call = dict(args=[receiver, *args], kwargs=kw, source="generated", typed=True)
            if len(encode(call)) <= 4096:
                yield call
            if context:
                if needs_argument and not receiver["args"]:
                    continue
                values = receiver["args"][:1] if needs_argument else []
                if needs_argument and factory:
                    class_name = factories.get(values[0].get("$ast")) if isinstance(values[0], dict) else None
                    if not class_name:
                        continue
                    values = [{"$type": class_name}]
                op = dict(function=name, args=values)
                configured = dict(receiver, context=op)
                scoped = dict(call, args=[configured, *args])
                if len(encode(scoped)) <= 4096:
                    yield scoped


def dispatch_receivers(owners, owner, init, lines, constants):
    """Resolve type-table inputs at any constructor position, including loops."""
    if not isinstance(init, ast.FunctionDef):
        return
    pos = (init.args.posonlyargs + init.args.args)[1:]
    params = pos + init.args.kwonlyargs
    if not params or len(params) > 24:
        return
    body = list(itertools.islice(ast.walk(init), 768))
    parameters = {p.arg for p in params}
    links = {name: (name, False) for name in parameters}
    for node in body:
        if isinstance(node, (ast.For, ast.comprehension)):
            source = getattr(node.iter, "id", None)
            if source in parameters and isinstance(node.target, ast.Name):
                links[node.target.id] = (source, True)
    options = {}
    for name, (source, many) in list(links.items())[:32]:
        entries = _syntax_entries(owners, owner, name, body)
        for kind, _ in itertools.islice(entries, 12):
            choices = options.setdefault(source, [])
            arg = {"$ast": kind}
            value = [arg] if many else arg
            if value not in choices:
                choices.append(value)
    if not options:
        return
    # The basic receiver already covers a single node at argument zero.
    if pos and set(options) == {pos[0].arg} and len(pos) - len(init.args.defaults) <= 1 and None not in init.args.kw_defaults:
        if all(type(value) is dict for value in options[pos[0].arg]):
            return
    seeds = list(itertools.islice(probes(init, True, lines, constants), 8))
    if not seeds:
        return
    def choose(key, value, index):
        if key in options:
            values = options[key]
            return values[index % len(values)]
        return {"$literal": value} if type(value) in (list, dict) else value
    seen = set()
    for index in range(12):
        args, kw = seeds[index % len(seeds)]
        values = [choose(p.arg, value, index) for p, value in zip(pos, args)]
        keys = {k: choose(k, v, index) for k, v in kw.items()}
        case = dict(args=values, kwargs=keys)
        key = encode(case)
        if key not in seen and len(key) <= 2048:
            seen.add(key)
            yield case
