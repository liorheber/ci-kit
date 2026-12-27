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


def receiver_examples(owners, owner, init, method, lines, constants):
    if owner not in owners:
        return
    receivers = list(_receiver_inputs(owners, owner, init, lines, constants))
    if not receivers:
        return
    calls = list(itertools.islice(probes(method, True, lines, constants), 4))
    for args, kw in calls:
        for receiver in receivers:
            call = dict(args=[receiver, *[{"$literal": v} for v in args]],
                        kwargs={k: {"$literal": v} for k, v in kw.items()},
                        source="generated", typed=True)
            if len(encode(call)) <= 4096:
                yield call
