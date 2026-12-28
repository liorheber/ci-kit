"""Embedded Python adapter. Discovery never imports the code under test."""
import ast
import dataclasses
import collections
import types
from collections.abc import Iterator
import datetime
import decimal
import enum
import inspect
import itertools
import json
import math
import os
from pathlib import Path
import sys

FUNCTIONS = (ast.FunctionDef, ast.AsyncFunctionDef)
LIMIT = 96
ITERATOR_LIMIT = 512


def encode(value):
    return json.dumps(value, sort_keys=True, allow_nan=False, separators=(",", ":"))


def literal(node):
    """Accept only call arguments that survive a JSON round trip unchanged."""
    value = ast.literal_eval(node)
    encoded = encode(value)
    if len(encoded) > 2048 or json.loads(encoded) != value:
        raise ValueError
    return value


def parametrize(fn):
    """Bind static pytest rows without loading pytest, fixtures or decorators."""
    for dec in fn.decorator_list:
        if not isinstance(dec, ast.Call) or getattr(dec.func, "attr", "") != "parametrize":
            continue
        if len(dec.args) < 2 or dec.keywords:
            continue
        fields, rows = dec.args[:2]
        if not isinstance(fields, ast.Constant) or not isinstance(fields.value, str):
            continue
        if not isinstance(rows, (ast.Tuple, ast.List)):
            continue
        names = [name.strip() for name in fields.value.split(",") if name.strip()]
        for row in rows.elts[:24]:
            if len(names) == 1:
                yield {names[0]: row}
            elif isinstance(row, (ast.List, ast.Tuple)) and len(row.elts) == len(names):
                yield dict(zip(names, row.elts))


def test_calls(path, names, instances):
    # Read a bounded number of source files, never execute test code. Require
    # a matching import so that common names like 'parse' don't cross modules.
    if request.get("skip_tests"):
        return
    module = module_context(path)[1]
    budget = 4 << 20
    for directory, dirs, files in os.walk(Path.cwd()):
        dirs[:] = sorted(d for d in dirs if not d.startswith(".") and
                         d not in ("venv", "node_modules", "vendor", "build", "dist"))
        for file in sorted(files):
            if not (file.endswith("_test.py") or file.startswith("test") and file.endswith(".py")):
                continue
            test = Path(directory, file)
            if test.is_symlink() or test.stat().st_size > 256 << 10:
                continue
            data = test.read_bytes()
            budget -= len(data)
            if budget < 0:
                return
            if module.split(".")[-1].encode() not in data:
                continue
            try:
                tree = ast.parse(data)
            except (SyntaxError, ValueError, RecursionError):
                continue
            aliases = dict(import_aliases(test, tree, module, names))
            if not aliases:
                continue
            if sum(map(len, instances.values())) < 16:
                for target, probe in instance_examples(test, tree, module, names):
                    group = instances.setdefault(target, [])
                    if len(group) < 4 and probe not in group:
                        group.append(probe)
                    if sum(map(len, instances.values())) >= 16:
                        break
            bindings = {}
            for node in ast.walk(tree):
                if isinstance(node, FUNCTIONS):
                    rows = list(parametrize(node))
                    if rows:
                        for call in ast.walk(node):
                            if isinstance(call, ast.Call):
                                bindings[call] = rows
            for call in ast.walk(tree):
                if not isinstance(call, ast.Call) or any(k.arg is None for k in call.keywords):
                    continue
                constructor = None
                if isinstance(call.func, ast.Attribute) and isinstance(call.func.value, ast.Call):
                    constructor = call.func.value
                    if any(k.arg is None for k in constructor.keywords):
                        continue
                    name = aliases.get(ast.unparse(constructor.func) + "()." + call.func.attr)
                else:
                    name = aliases.get(ast.unparse(call.func))
                if not name:
                    continue
                for row in bindings.get(call, [{}]):
                    def resolve(arg):
                        return literal(row.get(arg.id, arg) if isinstance(arg, ast.Name) else arg)
                    try:
                        args = [resolve(a) for a in call.args]
                        kwargs = {k.arg: resolve(k.value) for k in call.keywords}
                        if constructor:
                            args.insert(0, dict(args=[resolve(a) for a in constructor.args],
                                                kwargs={k.arg: resolve(k.value) for k in constructor.keywords}))
                    except (TypeError, ValueError, RecursionError):
                        continue
                    yield name, args, kwargs


# Small, deterministic probe domains. Prefer the declared type, then usage,
# then common parameter names. Untyped code also gets a few alternate shapes.
DOMAINS = {
    "int": [0, 1, -1, 2, 10, 100, -2, 3, 9, 99, 101, 255, 256],
    "float": [0.0, 1.0, -1.0, 0.5, -0.5, 1.5, 0.1, 2.5, 1e-8, 100.0],
    "bool": [False, True],
    "str": ["", "a", " ", "A", "0", "1", " a ", "a b", "AbC", "é", "ß", "a\nb", "a,b", "a/b", "."],
    "list": [[], [1], [1, 2], [2, 1], [1, 1], [0, -1, 2], ["a"], ["a", "b"], [None]],
    "dict": [{}, {"a": 1}, {"a": 0, "b": 2}, {"key": "value"}],
}


def iterable_input(arg, body):
    if arg.arg in ("iterable", "iterables", "iterator"):
        return True
    for node in body:
        if isinstance(node, (ast.For, ast.comprehension)):
            source = node.iter
        elif (isinstance(node, ast.Call) and node.args
              and getattr(node.func, "id", "") in (
                  "iter", "islice", "enumerate", "reversed", "sorted", "list",
                  "tuple", "frozenset", "set", "sum", "all", "any", "zip")):
            source = node.args[0]
        else:
            continue
        if isinstance(source, ast.Name) and source.id == arg.arg:
            return True
    return False


def hints(arg, body, default):
    name = arg.arg
    annotation = ast.unparse(arg.annotation).lower() if arg.annotation else ""
    if "sequence[" in annotation or "iterable[" in annotation:
        return "list"
    if "mapping[" in annotation:
        return "dict"
    for kind in ("list", "dict", "str", "float", "bool", "int"):
        if kind in annotation:
            return kind
    if isinstance(default, ast.Constant) and type(default.value).__name__ in DOMAINS:
        return type(default.value).__name__
    for node in body:
        if isinstance(node, ast.Compare):
            parts = [node.left, *node.comparators]
            if any(getattr(p, "id", "") == name for p in parts):
                for p in parts:
                    if isinstance(p, ast.Constant) and type(p.value) in (str, bool, float):
                        return type(p.value).__name__
        if isinstance(node, ast.Subscript) and getattr(node.value, "id", "") == name:
            if isinstance(node.slice, ast.Constant) and type(node.slice.value) is str:
                return "dict"
        if isinstance(node, ast.Attribute) and getattr(node.value, "id", "") == name:
            if node.attr in ("get", "keys", "items", "values", "setdefault"):
                return "dict"
            if node.attr in ("append", "extend", "sort", "reverse", "insert"):
                return "list"
            if hasattr(str, node.attr):
                return "str"
    if name in ("s", "text", "name", "path", "url", "key", "sep", "string", "prefix", "suffix"):
        return "str"
    if iterable_input(arg, body):
        return "list"
    if name in ("a_list", "items", "values", "xs", "nums", "numbers", "seq", "lst", "args"):
        return "list"
    if name in ("mapping", "options", "obj", "kwargs"):
        return "dict"
    return "int"


def _simple_ref(node):
    if isinstance(node, ast.Name):
        return node.id
    if isinstance(node, ast.Attribute) and isinstance(node.value, ast.Name):
        return node.value.id + "." + node.attr


def scalar(node, constants):
    """Recognize safe literal boundaries, including 1 << 31 and 10 ** 9."""
    if isinstance(node, (ast.Name, ast.Attribute)):
        return constants.get(ast.unparse(node))
    if isinstance(node, ast.Constant):
        value = node.value
        if type(value) is float and math.isfinite(value) or type(value) is bool:
            return value
        if type(value) is str and len(value) < 128 or type(value) is int and abs(value) <= 2**64:
            return value
    if isinstance(node, ast.UnaryOp) and isinstance(node.op, ast.USub):
        value = scalar(node.operand, constants)
        if type(value) in (float, int):
            return -value
    if isinstance(node, ast.BinOp) and isinstance(node.op, (ast.LShift, ast.Pow, ast.Sub, ast.Add)):
        a, b = scalar(node.left, constants), scalar(node.right, constants)
        if type(a) is int and type(b) is int and 0 <= b <= 64:
            value = {ast.LShift: lambda: a << b, ast.Pow: lambda: a**b,
                     ast.Sub: lambda: a - b, ast.Add: lambda: a + b}[type(node.op)]()
            if abs(value) <= 2**64:
                return value
    return None


def thresholds(expr, constants):
    parts = expr.elts[:12] if isinstance(expr, (ast.List, ast.Tuple, ast.Set)) else [expr]
    for part in parts:
        value = scalar(part, constants)
        if value is not None:
            yield value


def key_path(expr, name):
    keys = []
    while len(keys) < 5:
        if isinstance(expr, ast.Subscript):
            expr, key = expr.value, expr.slice
        elif isinstance(expr, ast.Call) and getattr(expr.func, "attr", "") == "get" and expr.args:
            expr, key = expr.func.value, expr.args[0]
        else:
            break
        if not isinstance(key, ast.Constant) or type(key.value) is not str or len(key.value) >= 128:
            return ()
        keys.append(key.value)
    return tuple(reversed(keys)) if getattr(expr, "id", "") == name else ()


def records(name, body, constants):
    # Probe nested JSON shapes as a whole. Single-key examples miss a guard
    # when a second, required key is read first.
    fields = {}
    for node in body:
        if len(fields) >= 12:
            break
        if isinstance(node, ast.Compare):
            for part, other in ((node.left, node.comparators[0]), (node.comparators[0], node.left)):
                path = key_path(part, name)
                if path:
                    choices = fields.setdefault(path, [])
                    for value in thresholds(other, constants):
                        choices.append(value)
                        if type(value) in (int, float):
                            choices.extend((value - 1, value + 1))
        elif isinstance(node, (ast.Subscript, ast.Call)):
            path = key_path(node, name)
            if path:
                fields.setdefault(path, [])

    def build(selected, value):
        obj = {}
        for path, choices in sorted(fields.items()):
            item = obj
            for key in path[:-1]:
                if type(item.get(key)) is not dict:
                    item[key] = {}
                item = item[key]
            item[path[-1]] = value if selected == path else (choices[0] if choices else 1)
        return obj

    for path, choices in fields.items():
        for value in choices[:8] + [1, 0, None, ""]:
            yield build(path, value)


def record_samples(name, body):
    """Prefer structurally valid rows for unpacking and finite star calls."""
    def member(node):
        return getattr(node, "id", None) or getattr(node, "attr", None)

    widths = set()
    checked_width = False
    starred = set()
    for expr in body:
        if isinstance(expr, (ast.For, ast.comprehension)) and getattr(expr.iter, "id", None) == name:
            target = expr.target
            if isinstance(target, (ast.List, ast.Tuple)) and all(isinstance(t, ast.Name) for t in target.elts):
                widths.add(len(target.elts))
            elif isinstance(target, ast.Name):
                starred.add(target.id)
    for call in body:
        if not isinstance(call, ast.Call):
            continue
        fn = member(call.func)
        if fn == "starmap" and len(call.args) == 2 and getattr(call.args[1], "id", None) == name:
            if member(call.args[0]) in ("repeat", "pow", "divmod"):
                widths.add(2)
        if fn in ("repeat", "pow", "divmod") and len(call.args) == 1 and isinstance(call.args[0], ast.Starred):
            if getattr(call.args[0].value, "id", None) in starred:
                widths.add(2)
    # Validators often check row length before indexing instead of
    # unpacking. Include ragged rows only where a width is visible.
    for node in body:
        if not isinstance(node, ast.Compare) or len(node.ops) != 1:
            continue
        for size, check in ((node.left, node.comparators[0]), (node.comparators[0], node.left)):
            if (isinstance(size, ast.Constant) and type(size.value) is int and 1 <= size.value <= 6
                    and isinstance(check, ast.Call) and getattr(check.func, "id", None) == "len"
                    and len(check.args) == 1 and getattr(check.args[0], "id", None) in starred):
                widths.add(size.value)
                checked_width = True
    if len(widths) != 1:
        return
    width = widths.pop()
    if not 1 <= width <= 6:
        return
    rows = [[1] * width, list(range(1, width + 1)), ["a"] * width, [0] * width]
    if width == 2:
        rows.extend([["a", 0], ["b", 2], ["a", 1], [1, "x"]])
    # Width inferred from unpacking or starmap alone is a precondition.
    # A short row may turn a finite repeat into an infinite iterator.
    ragged = []
    if checked_width:
        ragged = [[rows[2][:-1]], [[]], [rows[2] + ["b"]],
                  [rows[2], rows[2][:-1]], [rows[0][:-1], rows[0]]]
    return [[], *[[row] for row in rows], rows[:2], rows[1::-1], [rows[0], rows[0]],
            *([rows[4:7], rows[5:7]] if width == 2 else []), *ragged]


def domain(arg, body, default, constants):
    kind = hints(arg, body, default)
    annotation = ast.unparse(arg.annotation) if arg.annotation else ""
    if isinstance(arg.annotation, ast.Subscript) and ast.unparse(arg.annotation.value).endswith("Literal"):
        choices = arg.annotation.slice
        try:
            return [literal(n) for n in (choices.elts if isinstance(choices, ast.Tuple) else [choices])]
        except (ValueError, TypeError, RecursionError):
            pass
    rows = record_samples(arg.arg, body)
    if rows:
        kind = "list"
    samples = rows or DOMAINS[kind]
    if not rows and kind == "list" and "[str]" in annotation:
        samples = [[], ["a"], ["a", "b"], ["b", "a"], ["a", "a"], [""], ["", "a"]]
    if not rows and kind == "list" and "[int]" in annotation:
        samples = [items for items in samples if all(type(v) is int for v in items)]
    values = [samples[0]]
    if kind == "dict":
        values.extend(itertools.islice(records(arg.arg, body, constants), 32))
    if "Optional" in annotation or "None" in annotation:
        values.append(None)
    for node in body:
        if len(values) >= 32:
            break
        if isinstance(node, ast.Compare):
            parts = [node.left, *node.comparators]
            if not any(isinstance(n, ast.Name) and n.id == arg.arg for p in parts for n in ast.walk(p)):
                continue
            for part in parts:
                for n in thresholds(part, constants):
                    if type(n) in (int, float):
                        if kind in ("list", "str") and type(n) is int and 0 <= n <= 128:
                            values.extend(samples[1] * size for size in (n, n + 1, n - 1))
                        elif kind in ("int", "float"):
                            values.extend([n, n - 1, n + 1])
                    if isinstance(n, str) and (kind == "str" or arg.annotation is None):
                        values.extend([n, n.swapcase(), n + " "])
                if isinstance(part, ast.Constant) and part.value is None:
                    values.append(None)
        if kind == "str" and isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute):
            if getattr(node.func.value, "id", "") == arg.arg and node.args:
                first = node.args[0]
                if isinstance(first, ast.Constant) and type(first.value) is str and len(first.value) <= 64:
                    s = first.value
                    values.extend([s, s + "a", "a" + s, "a" + s + "b"])
    values.extend(samples)
    if not rows and arg.annotation is None and not iterable_input(arg, body) and (default is None or getattr(default, "value", None) is None):
        values.extend([0, 1, "", "a", " A ", [], [1], [1, 2], {}, {"a": 1}, None, False, True, 0.5])
    return list({encode(v): v for v in values}.values())


def scales(body, constants):
    # Formatting and unit conversions can round *across* the next unit.
    # Use bases from arithmetic in this function, not comments or docstrings.
    bases = []
    nonlinear = False
    for node in body:
        if isinstance(node, ast.BinOp) and isinstance(node.op, (ast.Pow, ast.Div, ast.FloorDiv)):
            nonlinear = True
        if isinstance(node, ast.Call) and getattr(node.func, "id", "") in ("log", "log10", "round"):
            nonlinear = True
        if isinstance(node, (ast.Constant, ast.Name)):
            n = scalar(node, constants)
            if type(n) in (int, float) and 10 <= n <= 10000 and int(n) == n and n not in bases:
                bases.append(int(n))
    if nonlinear:
        for base in bases[:3]:
            for magnitude in (base, base * base):
                for delta in (-1, 0, 1):
                    yield magnitude + delta


def probes(fn, method, lines, constants, patterns=None, subjects=None, joint=False):
    pos = fn.args.posonlyargs + fn.args.args
    if method and "staticmethod" not in [getattr(d, "id", "") for d in getattr(fn, "decorator_list", ())]:
        pos = pos[1:]
    kw = fn.args.kwonlyargs
    args = pos + kw
    if len(args) > 24:
        return
    body = sorted(ast.walk(fn), key=lambda n: getattr(n, "lineno", 0) not in lines)
    required = len(pos) - len(fn.args.defaults)
    defaults = [None] * required + fn.args.defaults + fn.args.kw_defaults
    domains = [domain(arg, body, default, constants) for arg, default in zip(args, defaults)]

    if patterns:
        for arg, domain_values in zip(args, domains):
            domain_values[:0] = patterns.get(arg.arg, ())

    def call(values, omit_defaults=False):
        args, kwargs = [], {}
        for i, value in enumerate(values):
            if omit_defaults and defaults[i] is not None:
                continue
            if i < len(pos):
                args.append(value)
            else:
                kwargs[kw[i - len(pos)].arg] = value
        return args, kwargs

    baseline = [d[0] for d in domains]
    opaque_defaults = False
    for i, default in enumerate(defaults):
        if default is not None:
            try:
                baseline[i] = literal(default)
            except (TypeError, ValueError, RecursionError):
                opaque_defaults = True
    yield call(baseline, True)
    if subjects:
        for values in itertools.islice(text_variants(args, defaults, baseline, subjects), 36):
            yield call(values)
    if joint:
        for chosen in structured_probes(fn, args, lines, constants):
            values = [chosen.get(arg.arg, value) for arg, value in zip(args, baseline)]
            yield call(values)
    # Supplying every option at once replaces nonliteral defaults (such as
    # sentinels) with guesses. Exercise each independently by keyword.
    if opaque_defaults or len(fn.args.defaults) + len(kw) >= 5:
        for i, param in enumerate(args):
            if defaults[i] is None or param in fn.args.posonlyargs:
                continue
            actual, keywords = call(baseline, True)
            keywords[param.arg] = next((v for v in domains[i] if v != baseline[i]), baseline[i])
            yield actual, keywords
    if required and hints(pos[0], body, None) in ("int", "float", "str"):
        for value in scales(body, constants):
            values = baseline.copy()
            values[0] = str(value) if hints(pos[0], body, None) == "str" else value
            yield call(values, True)
    if fn.args.vararg:
        if any(isinstance(n, (ast.Yield, ast.YieldFrom)) for n in body):
            # Variadic merge and zip operations consume each argument as
            # a separate iterable. Include empty, equal and interleaved runs.
            for streams in ([[]], [[1]], [[1, 3], [2, 4]], [[1, 2], [1, 2]], [[], [0]], [["a"], ["b"]]):
                args, kwargs = call(baseline)
                yield args + streams, kwargs
        for extra in ([1], [0, 1], ["a", "b"], [1, 1, 2]):
            args, kwargs = call(baseline)
            yield args + extra, kwargs
    if not domains:
        return
    # Walk across domains in lockstep and vary one argument at a time. Use a
    # nonzero second baseline to reach guards such as n > 0 and m > 0.
    alternate = [d[min(1, len(d) - 1)] for d in domains]
    for j in range(max(map(len, domains))):
        yield call([d[j % len(d)] for d in domains])
        for i, choices in enumerate(domains):
            if j >= len(choices):
                continue
            for seed in (baseline, alternate):
                values = seed.copy()
                values[i] = choices[j]
                yield call(values)


def module_context(path):
    # Include namespace packages, which deliberately lack __init__.py.
    root = Path.cwd()
    for folder in path.parents:
        if folder == root:
            break
        if folder.name == "src" or (folder / "pyproject.toml").is_file() or (folder / "setup.py").is_file():
            root = folder
            break
    parts = list(path.relative_to(root).with_suffix("").parts)
    if parts[-1] == "__init__":
        parts.pop()
    return root, ".".join(parts)


def references(node, owner):
    for expr in ast.walk(node):
        if isinstance(expr, ast.Name) and isinstance(expr.ctx, ast.Load):
            yield expr.id
        if isinstance(expr, ast.Attribute) and isinstance(expr.ctx, ast.Load):
            attrs = []
            while isinstance(expr, ast.Attribute):
                attrs.append(expr.attr)
                expr = expr.value
            if isinstance(expr, ast.Name):
                ref = owner if owner and expr.id in ("self", "cls") else expr.id
                yield ".".join([ref, *reversed(attrs)])


def initializer(cls):
    explicit = next((m for m in cls.body if isinstance(m, FUNCTIONS) and m.name == "__init__"), None)
    if explicit:
        return explicit
    # Infer ordinary dataclass constructor parameters for probe generation.
    # Execution always calls the real constructor, including __post_init__.
    decorators = [d.func if isinstance(d, ast.Call) else d for d in cls.decorator_list]
    if not any(ast.unparse(d) in ("dataclass", "dataclasses.dataclass") for d in decorators):
        return None
    fields, defaults = [], []
    for node in cls.body:
        if not isinstance(node, ast.AnnAssign) or not isinstance(node.target, ast.Name):
            continue
        if "ClassVar" in ast.unparse(node.annotation):
            continue
        if isinstance(node.value, ast.Call) and ast.unparse(node.value.func) in ("field", "dataclasses.field"):
            if any(k.arg == "init" and getattr(k.value, "value", None) is False for k in node.value.keywords):
                continue
        fields.append(ast.arg(arg=node.target.id, annotation=node.annotation))
        defaults.append(node.value)
    # Keyword-only probes work for both kw_only and ordinary constructors.
    params = ast.arguments(posonlyargs=[], args=[ast.arg(arg="self")], kwonlyargs=fields,
                           kw_defaults=defaults, defaults=[], vararg=None, kwarg=None)
    return ast.Lambda(args=params, body=ast.Constant(value=None))


def affected(tree, lines, imports=()):
    # A change in a constant, class attribute or wrapped helper can be reached
    # through an unchanged API. Follow module-local references to a fixed point.
    touched = set(imports)
    dependencies, functions = {}, {}

    def edited(stmt):
        decorators = getattr(stmt, "decorator_list", ())
        start = min([d.lineno for d in decorators] + [stmt.lineno])
        return lines is not None and (not lines or any(start <= line <= stmt.end_lineno for line in lines))

    for node in tree.body:
        owner = node.name if isinstance(node, ast.ClassDef) else ""
        prefix = owner + "." if owner else ""
        init = initializer(node) if owner else None
        for item in node.body if owner else [node]:
            if isinstance(item, FUNCTIONS):
                key = prefix + item.name
                if not item.name.startswith("__"):
                    functions[key] = item, init
                names = [key]
            elif isinstance(item, (ast.Assign, ast.AnnAssign, ast.AugAssign)):
                targets = item.targets if isinstance(item, ast.Assign) else [item.target]
                names = [prefix + t.id for target in targets for t in ast.walk(target) if isinstance(t, ast.Name)]
            elif isinstance(item, (ast.Import, ast.ImportFrom)):
                names = [prefix + (a.asname or a.name.split(".")[0]) for a in item.names]
            else:
                continue
            refs = set(references(item, owner))
            if owner and isinstance(item, FUNCTIONS):
                refs.update((owner + ".__init__", owner + ".__post_init__"))
            for name in names:
                dependencies[name] = refs
            if edited(item):
                touched.update(names)
    for _ in range(6):
        more = {key for key, refs in dependencies.items() if refs & touched} - touched
        if not more:
            break
        touched.update(more)
    return {name: spec for name, spec in functions.items() if name in touched}, touched


def import_aliases(path, tree, source, names):
    import importlib.util

    module = module_context(path)[1]
    package = module if path.name == "__init__.py" else module.rpartition(".")[0]
    for node in ast.walk(tree):
        if not isinstance(node, (ast.Import, ast.ImportFrom)):
            continue
        parent = ""
        if isinstance(node, ast.ImportFrom):
            try:
                parent = importlib.util.resolve_name("." * node.level + (node.module or ""), package)
            except (ValueError, ImportError):
                continue
        for alias in node.names:
            full = ".".join(filter(None, [parent, alias.name]))
            binding = alias.asname or alias.name
            if full == source:
                for name in names:
                    yield binding + "." + name, name
            elif parent == source:
                for name in names:
                    if name.split(".")[0].removesuffix("()") == alias.name:
                        yield binding + name[len(alias.name):], name


def callers(path, names):
    root, source = module_context(path)
    if not source or not names:
        return
    budget = 4 << 20
    marker = source.split(".")[-1].encode()
    for folder, dirs, files in os.walk(root):
        dirs[:] = sorted(d for d in dirs if not d.startswith(".") and d not in
                         ("tests", "test", "venv", "node_modules", "vendor", "build", "dist", "docs"))
        for file in sorted(files):
            if not file.endswith(".py") or file.startswith("test_") or file.endswith("_test.py"):
                continue
            candidate = Path(folder, file)
            if candidate == path or candidate.is_symlink() or candidate.stat().st_size > 256 << 10:
                continue
            data = candidate.read_bytes()
            budget -= len(data)
            if budget < 0:
                return
            if marker not in data:
                continue
            try:
                tree = ast.parse(data)
            except (SyntaxError, ValueError, RecursionError):
                continue
            aliases = dict(import_aliases(candidate, tree, source, names))
            if aliases:
                found, _ = affected(tree, None, aliases)
                if found:
                    yield candidate, found, aliases


def discover(path, lines):
    tree = ast.parse(path.read_bytes())
    functions, touched = affected(tree, lines)
    constants = {}
    for statement in tree.body:
        if isinstance(statement, (ast.Assign, ast.AnnAssign)):
            names = statement.targets if isinstance(statement, ast.Assign) else [statement.target]
            for name in names:
                if isinstance(name, ast.Name):
                    constants[name.id] = scalar(statement.value, constants)
    classes = {node.name: method_plans(node) for node in tree.body
               if isinstance(node, ast.ClassDef) and any(k.startswith(node.name + ".") for k in functions)}
    results = targets(path, functions, lines, constants, classes, tree)
    # Limit indirect callers so a popular helper cannot monopolize the budget.
    remaining = 8
    for caller, functions, aliases in callers(path, touched):
        selected = dict(list(functions.items())[:remaining])
        imported = {alias: constants[name] for alias, name in aliases.items() if name in constants}
        results.extend(targets(caller, selected, set(), imported))
        remaining -= len(selected)
        if not remaining:
            break
    return results


def targets(path, functions, lines, constants, classes=None, tree=None):
    if not functions:
        return []
    owners = {n.name: n for n in tree.body if isinstance(n, ast.ClassDef)} if tree else {}
    methods = {}
    for name, (fn, initializer) in functions.items():
        if initializer and not any(getattr(d, "id", "") in ("classmethod", "staticmethod") for d in fn.decorator_list):
            params = initializer.args
            required = len(params.posonlyargs) + len(params.args) - len(params.defaults) > 1
            if required or None in params.kw_defaults:
                name = name.replace(".", "().", 1)
        methods[name] = fn, initializer
    examples = {name: [] for name in methods}
    instances = {}
    for name, args, kwargs in test_calls(path, methods, instances):
        if len(examples[name]) < 24:
            examples[name].append((args, kwargs))
    results = []
    for name, (fn, initializer) in methods.items():
        unique = {}
        patterns, subjects = pattern_examples(tree, fn, constants) if tree else ({}, {})
        ordinary = probes(fn, "." in name, lines, constants, patterns, subjects, joint=True)
        # Keep a small share of valid format examples ahead of branch
        # guesses so a long list of constants cannot starve them.
        early = list(itertools.islice(ordinary, 12)) if patterns or subjects else []
        generated = itertools.chain(early, branch_probes(fn, "." in name, lines, constants), ordinary)
        if "()." in name:
            generated = with_constructor(initializer, generated, lines, constants)
        typed = itertools.chain(typed_examples(fn, "." in name, lines, constants),
                                object_examples(fn, "." in name, lines, constants, owners))
        if "()." in name:
            typed = with_constructor(initializer, typed, lines, constants)
        for source, calls, use_types in (("test", examples[name], False), ("generated", typed, True),
                                         ("generated", generated, False)):
            for args, kwargs in calls:
                key = encode([args, kwargs, use_types])
                if len(key) <= 4096:
                    unique.setdefault(key, dict(args=args, kwargs=kwargs, source=source, typed=use_types))
                if len(unique) >= LIMIT:
                    break
        inputs = instances.pop(name, []) + list(unique.values())
        owner, _, method = name.partition(".")
        if owner.endswith("()"):
            more = receiver_examples({**owners, "<module>": tree}, owner[:-2], initializer, fn, lines, constants)
            inputs.extend(itertools.islice(more, 24))
        if classes and method:
            plans = classes.get(owner.removesuffix("()"), {})
            extra = list(stateful_inputs(method, plans, inputs))
            inputs.extend(extra)
        results.append(dict(path=path.relative_to(Path.cwd()).as_posix(), name=name, inputs=inputs))
    # Explicit values for optional constructor parameters need the Class()
    # receiver convention even when ordinary probes default-construct it.
    for name, inputs in instances.items():
        results.append(dict(path=path.relative_to(Path.cwd()).as_posix(), name=name, inputs=inputs))
    return results


def with_constructor(initializer, generated, lines, constants):
    # Probe both the constructor and method without a Cartesian explosion.
    receivers = [dict(args=a, kwargs=k) for a, k in itertools.islice(probes(initializer, True, lines, constants), LIMIT)]
    methods = list(itertools.islice(generated, LIMIT))
    if not methods or not receivers:
        return
    for i in range(max(len(methods), len(receivers))):
        for j, k in ((0, i), (i, 0), (i, i)):
            args, kwargs = methods[k % len(methods)]
            yield [receivers[j % len(receivers)], *args], kwargs


def load_module(path):
    import importlib.util

    root, module_name = module_context(path)
    sys.path[:0] = [str(root), str(Path.cwd()), str(Path.cwd() / "src")]
    module_name = module_name or "_ci_kit_target"
    parts = module_name.split(".")
    if len(parts) > 1:
        __import__(".".join(parts[:-1]))
    if module_name in sys.modules and getattr(sys.modules[module_name], "__file__", None) == str(path):
        module = sys.modules[module_name]
    else:
        spec = importlib.util.spec_from_file_location(module_name, path)
        module = importlib.util.module_from_spec(spec)
        sys.modules[module_name] = module
        spec.loader.exec_module(module)
    return module


class ConstructorFailure(Exception):
    pass


def construct(cls, params, session, descriptor=None):
    key = (cls, json.dumps(descriptor, ensure_ascii=True)) if session is not None else None
    if session is not None and key in session:
        return session[key]
    try:
        instance = cls(*params["args"], **params.get("kwargs", {}))
    except InvalidFixture:
        raise
    except (Exception, SystemExit) as exc:
        raise ConstructorFailure(type(exc).__qualname__) from None
    if session is not None:
        session[key] = instance
    return instance


def prepare_instance(instance, operations):
    if not operations:
        return instance
    if isinstance(instance, type):
        raise TypeError
    for op in operations:
        try:
            configured = follow_result(instance, [op])
        except InvalidFixture:
            raise
        except (Exception, SystemExit) as exc:
            # A failed setup is not a missing target method.
            raise ConstructorFailure(type(exc).__qualname__) from None
        if configured is not None:
            instance = configured
    return instance


def resolve(module, name, args, session, raw_args, prepare, context_scope):
    if "." not in name:
        return getattr(module, name), args
    owner, attr = name.split(".", 1)
    if owner.endswith("()"):
        init = args[0]
        if not isinstance(init, dict) or set(init) - {"args", "kwargs", "context"}:
            raise TypeError
        if not isinstance(init.get("args"), list) or not isinstance(init.get("kwargs", {}), dict):
            raise TypeError
        if "context" in init:
            if (context_scope is None or prepare or not isinstance(raw_args[0], dict)
                    or "context" not in raw_args[0] or not attr.isidentifier() or attr.startswith("_")
                    or not owner[:-2].isidentifier() or owner.startswith("_")):
                raise InvalidFixture
            cls = project_type(vars(module)[owner[:-2]])
            instance = construct(cls, init, session, raw_args[0])
            enter_receiver_context(instance, init["context"], context_scope)
        else:
            instance = construct(getattr(module, owner[:-2]), init, session, raw_args[0])
        args = args[1:]
        if "." in attr:
            # Resolve a short public property path without evaluating an
            # expression. Only the final member can receive arguments.
            members = attr.split(".")
            if len(members) > 5 or any(not m.isidentifier() or m.startswith("_") for m in members):
                raise TypeError

            def invoke(*pos, **kw):
                value = instance
                for member in members:
                    value = getattr(value, member)
                if callable(value):
                    return value(*pos, **kw)
                if pos or kw:
                    raise TypeError
                return value

            return invoke, args
    else:
        cls = getattr(module, owner)
        if isinstance(inspect.getattr_static(cls, attr), (staticmethod, classmethod)):
            if prepare:
                raise TypeError
            return getattr(cls, attr), args
        instance = construct(cls, {"args": []}, session)
    if prepare:
        if isinstance(inspect.getattr_static(type(instance), attr, None), (staticmethod, classmethod)):
            raise TypeError
        instance = prepare_instance(instance, prepare)
    if isinstance(inspect.getattr_static(type(instance), attr, None), property):
        return lambda: getattr(instance, attr), args
    return getattr(instance, attr), args


class IterationFailure(Exception):
    pass


def stable(value, depth=0, remaining=None):
    # Avoid repr(), object IDs and arbitrary conversion methods.
    if depth > 16:
        raise ValueError
    if value is None or type(value) in (str, int, bool):
        return value
    if type(value) is float:
        return value if math.isfinite(value) else {"$float": str(value)}
    if remaining is not None and isinstance(value, Iterator):
        # Read each group before advancing its parent. groupby and many
        # streaming parsers share a cursor between the parent and its children.
        items = []
        try:
            while True:
                try:
                    item = next(value)
                except StopIteration:
                    break
                except (Exception, SystemExit) as exc:
                    raise IterationFailure(type(exc).__qualname__) from None
                if remaining[0] == 0:
                    raise ValueError
                remaining[0] -= 1
                items.append(stable(item, depth + 1, remaining))
        finally:
            if inspect.isgenerator(value):
                value.close()
        return {"$generator": items}
    if isinstance(value, type):
        return {"$type": value.__module__ + "." + value.__qualname__}
    if type(value) is range:
        return {"$range": [value.start, value.stop, value.step]}
    if type(value) is bytearray:
        return {"$bytearray": value.hex()}
    if type(value) in (collections.deque, type({}.items()), type({}.values()), type({}.keys())):
        if len(value) > ITERATOR_LIMIT:
            raise ValueError
        items = [stable(item, depth + 1, remaining) for item in value]
        if type(value) is collections.deque:
            return {"$deque": items, "maxlen": value.maxlen}
        return {"$" + type(value).__name__: items}
    if type(value) is bytes:
        return {"$bytes": value.hex()}
    if type(value) in (datetime.date, datetime.time, datetime.datetime):
        return {"$" + type(value).__name__: value.isoformat()}
    if type(value) is datetime.timedelta:
        return {"$timedelta": [value.days, value.seconds, value.microseconds]}
    if type(value) is decimal.Decimal:
        return {"$decimal": str(value)}
    if isinstance(value, ast.AST) and type(value).__module__ == "ast":
        return {"$ast": ast.dump(value, include_attributes=True)}
    if isinstance(value, enum.Enum):
        return {"$enum": type(value).__qualname__, "name": value.name, "value": stable(value.value, depth + 1, remaining)}
    if dataclasses.is_dataclass(value) and not isinstance(value, type):
        # Do not expose repr-hidden fields or silently call two such values equal.
        if any(not f.repr or f.name.startswith("_") for f in dataclasses.fields(value)):
            raise TypeError
        return {"$dataclass": type(value).__qualname__, "fields": {
            field.name: stable(getattr(value, field.name), depth + 1, remaining) for field in dataclasses.fields(value)}}
    if isinstance(value, tuple) and hasattr(type(value), "_fields"):
        return {"$namedtuple": type(value).__qualname__,
                "fields": {k: stable(v, depth + 1, remaining) for k, v in zip(value._fields, value)}}
    if type(value) in (list, tuple, set, frozenset):
        items = [stable(v, depth + 1, remaining) for v in value]
        if type(value) is list:
            return items
        if type(value) is not tuple:
            items.sort(key=encode)
        return {"$" + type(value).__name__: items}
    if type(value) is dict:
        if any(type(k) is not str for k in value):
            pairs = [(stable(k, depth + 1, remaining), stable(v, depth + 1, remaining)) for k, v in value.items()]
            return {"$dict": sorted(pairs, key=encode)}
        items = {k: stable(v, depth + 1, remaining) for k, v in value.items()}
        return {"$dict": sorted(items.items())} if any(k.startswith("$") for k in items) else items
    try:
        return stable_record(value, depth, remaining)
    except TypeError:
        return stable_sequence(value, depth, remaining)


async def collect_async(generator):
    items = []
    try:
        async for item in generator:
            items.append(item)
            if len(items) > ITERATOR_LIMIT:
                break
    finally:
        await generator.aclose()
    return items


def evaluate(module, name, case, session, scope, shared):
    args = case.get("args") or []
    kwargs = case.get("kwargs") or {}
    steps = case.get("then") or []
    prepare = case.get("prepare") or []
    typed = case.get("typed", False)
    receiver = case.get("receiver")
    if typed:
        try:
            args, kwargs, steps, receiver, prepare = fixture(module, [args, kwargs, steps, receiver, prepare], scope)
        except (Exception, SystemExit):
            return {"kind": "invalid_fixture"}
    before, opaque = argument_state(args, kwargs, steps, typed, prepare, scope)
    # A real missing API is distinct from a module that cannot be imported.
    # Only report it for an explicit public call and a working opposite side.
    symbol = case.get("step") or name
    owner, _, method = symbol.partition(".")
    owner = owner.removesuffix("()")
    if receiver is None and owner.isidentifier() and not owner.startswith("_"):
        if not hasattr(module, owner):
            return {"kind": "missing", "value": symbol}
    try:
        if receiver is not None:
            fn, call_args = getattr(prepare_instance(receiver, prepare), public_name(symbol)), args
        else:
            context_scope = scope if typed and not shared else None
            fn, call_args = resolve(module, symbol, args, session, case.get("args") or [], prepare, context_scope)
        if not callable(fn):
            return {"kind": "unsupported"}
    except AttributeError:
        if receiver is not None or method.isidentifier() and not method.startswith("_"):
            return {"kind": "missing", "value": symbol}
        return {"kind": "unsupported"}
    except InvalidFixture:
        raise
    except ConstructorFailure as exc:
        return {"kind": "throw", "value": exc.args[0]}
    except Exception:
        return {"kind": "unsupported"}
    tag = ""
    try:
        result = fn(*call_args, **kwargs)
        if inspect.iscoroutine(result):
            import asyncio
            result = asyncio.run(result)
        result = follow_result(result, steps)
        if inspect.isasyncgen(result):
            import asyncio
            tag = "$async_generator"
            result = asyncio.run(collect_async(result))
    except InvalidFixture:
        return {"kind": "invalid_fixture"}
    except (Exception, SystemExit) as exc:
        # Messages frequently contain incidental file locations or input data.
        outcome = {"kind": "throw", "value": type(exc).__qualname__}
    else:
        if tag and len(result) > ITERATOR_LIMIT:
            return {"kind": "unsupported"}
        # Only drain returned iterators. Never advance an argument merely
        # to snapshot it. Share one item budget across all nested iterators.
        try:
            value = stable(result, remaining=[ITERATOR_LIMIT - (len(result) if tag else 0)])
        except IterationFailure as exc:
            outcome = {"kind": "throw", "value": exc.args[0]}
        else:
            outcome = {"kind": "return", "value": {tag: value} if tag else value}
    after, opaque_after = argument_state(args, kwargs, steps, typed, prepare, scope)
    if opaque or opaque_after:
        outcome["opaque"] = True
    if encode(before) != encode(after):
        outcome["after"] = after
    if case.get("observe"):
        # Observe the bound instance, including when the method returns None.
        # A broken follow-up is not a failure of the original method.
        if outcome["kind"] != "return" or not inspect.ismethod(fn) or isinstance(fn.__self__, type):
            return {"kind": "unsupported"}
        value = stable(follow_result(fn.__self__, [case["observe"]]))
        outcome.setdefault("after", {})["observed"] = value
    return outcome


def execute(path, name, inputs):
    trace = ChangedLineTrace(request.get("trace"))
    import random
    random.seed(request.get("seed", 0))
    module = load_module(path)
    outcomes = []
    session = {} if any(c.get("step") for c in inputs) else None
    shared = session is not None or any(c.get("source") == "setup" for c in inputs)
    with FixtureScope() as sequence:
        for case in inputs:
            try:
                with FixtureScope() as local:
                    scope = sequence if shared else local
                    outcome = trace.run(evaluate, module, name, case, session, scope, shared)
                    # Early constructor or lookup failures can skip argument_state.
                    for log in scope.logs:
                        log.snapshot()
                    if len(encode({k: v for k, v in outcome.items() if k != "lines"})) > 16384:
                        raise ValueError
            except InvalidFixture:
                outcome = {"kind": "invalid_fixture"}
            except Exception:
                outcome = {"kind": "unsupported"}
            outcomes.append(outcome)
    return outcomes


request = json.load(sys.stdin)
target = Path(request["path"]).resolve(strict=True)
target.relative_to(Path.cwd())
if "lines" in request:
    response = discover(target, set(request["lines"] or []))
else:
    # Keep both print() and direct writes to stdout off the protocol stream.
    output = os.dup(1)
    with open(os.devnull, "w") as sink:
        os.dup2(sink.fileno(), 1)
    response = execute(target, request["name"], request["inputs"] or [])
    with os.fdopen(output, "w", encoding="ascii") as stream:
        stream.write(encode(response))
    sys.exit(0)
sys.stdout.write(encode(response))
