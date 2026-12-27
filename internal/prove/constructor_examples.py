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


def _syntax_kinds(owners, owner, fn, param):
    # Only follow direct table lookups indexed by type(param). The class
    # body supplies admissible keys. Never evaluate the table's values.
    body = list(itertools.islice(ast.walk(fn), 1024))
    names = set()
    for sub in body:
        if not isinstance(sub, ast.Subscript):
            continue
        key = sub.slice
        if (isinstance(key, ast.Call) and getattr(key.func, "id", None) == "type"
                and len(key.args) == 1 and getattr(key.args[0], "id", None) == param):
            table = sub.value
            if isinstance(table, ast.Attribute) and isinstance(table.value, ast.Name):
                cls = owner if table.value.id in ("self", "cls") else table.value.id
                if cls in owners:
                    names.add((cls, table.attr))
    if not names:
        return []
    allowed = {type(n).__name__ for n in syntax_nodes()}
    kinds = []
    for cls, table in sorted(names)[:4]:
        for node in owners[cls].body[:256]:
            if not (isinstance(node, ast.Assign) and len(node.targets) == 1
                    and getattr(node.targets[0], "id", None) == table and isinstance(node.value, ast.Dict)):
                continue
            kinds.extend(k.attr for k in node.value.keys[:128] if isinstance(k, ast.Attribute)
                         and getattr(k.value, "id", None) == "ast" and k.attr in allowed)
    return list(dict.fromkeys(kinds))[:16]


def _receiver_inputs(owners, owner, init, lines, constants):
    if not isinstance(init, ast.FunctionDef):
        return
    params = (init.args.posonlyargs + init.args.args)[1:]
    if not params or len(params) > 24:
        return
    first = params[0].arg
    kinds = _syntax_kinds(owners, owner, init, first)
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
        for node in itertools.islice(ast.walk(fn), 256):
            if not isinstance(node, ast.Call) or not isinstance(node.func, ast.Attribute):
                continue
            field = node.func.value
            if not (isinstance(field, ast.Attribute) and getattr(field.value, "id", None) == pos[0].arg):
                continue
            if node.func.attr == "append":
                pushed.add(field.attr)
            if node.func.attr == "pop":
                popped.add(field.attr)
        if pushed & popped & used:
            return fn.name, len(pos) > 1 and not fn.args.defaults


def receiver_examples(owners, owner, init, method, lines, constants):
    if owner not in owners:
        return
    receivers = list(_receiver_inputs(owners, owner, init, lines, constants))
    context = _stack_context(owners[owner], method)
    if not receivers:
        if not context:
            return
        for args, kw in itertools.islice(probes(init, True, lines, constants), 4):
            receivers.append(dict(args=[{"$literal": v} for v in args],
                                  kwargs={k: {"$literal": v} for k, v in kw.items()}))
        if not receivers:
            return
    calls = []
    if receivers[0]["args"] and "$ast" in receivers[0]["args"][0]:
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
                name, needs_argument = context
                if needs_argument and not receiver["args"]:
                    continue
                op = dict(function=name, args=receiver["args"][:1] if needs_argument else [])
                configured = dict(receiver, context=op)
                scoped = dict(call, args=[configured, *args])
                if len(encode(scoped)) <= 4096:
                    yield scoped
