"""Embedded Python adapter. Discovery never imports the code under test."""
import ast
import inspect
import json
import math
import os
from pathlib import Path
import sys

FUNCTIONS = (ast.FunctionDef, ast.AsyncFunctionDef)
LIMIT = 96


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


def test_calls(path, names):
    # Read a bounded number of source files, never execute test code. Require
    # a matching import so that common names like 'parse' don't cross modules.
    module = path.stem if path.stem != "__init__" else path.parent.name
    budget = 4 << 20
    for directory, dirs, files in os.walk("."):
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
            if module.encode() not in data:
                continue
            try:
                tree = ast.parse(data)
            except (SyntaxError, ValueError, RecursionError):
                continue
            aliases, bindings = {}, {}
            for node in ast.walk(tree):
                if isinstance(node, ast.ImportFrom) and (node.module or "").split(".")[-1] == module:
                    for alias in node.names:
                        for name in names:
                            if name.split(".")[0] == alias.name:
                                aliases[(alias.asname or alias.name) + name[len(alias.name):]] = name
                if isinstance(node, (ast.Import, ast.ImportFrom)):
                    for alias in node.names:
                        if alias.name.split(".")[-1] == module:
                            for name in names:
                                aliases[(alias.asname or alias.name) + "." + name] = name
                if isinstance(node, FUNCTIONS):
                    rows = list(parametrize(node))
                    if rows:
                        for call in ast.walk(node):
                            if isinstance(call, ast.Call):
                                bindings[call] = rows
            for call in ast.walk(tree):
                if not isinstance(call, ast.Call) or any(k.arg is None for k in call.keywords):
                    continue
                name = aliases.get(ast.unparse(call.func))
                if not name:
                    continue
                for row in bindings.get(call, [{}]):
                    def resolve(arg):
                        return literal(row.get(arg.id, arg) if isinstance(arg, ast.Name) else arg)
                    try:
                        args = [resolve(a) for a in call.args]
                        kwargs = {k.arg: resolve(k.value) for k in call.keywords}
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
    if name in ("a_list", "items", "values", "xs", "nums", "numbers", "seq", "lst", "args"):
        return "list"
    if name in ("mapping", "options", "obj", "kwargs"):
        return "dict"
    return "int"


def domain(arg, body, default):
    kind = hints(arg, body, default)
    annotation = ast.unparse(arg.annotation) if arg.annotation else ""
    if isinstance(arg.annotation, ast.Subscript) and ast.unparse(arg.annotation.value).endswith("Literal"):
        choices = arg.annotation.slice
        try:
            return [literal(n) for n in (choices.elts if isinstance(choices, ast.Tuple) else [choices])]
        except (ValueError, TypeError, RecursionError):
            pass
    samples = DOMAINS[kind]
    if kind == "list" and "[str]" in annotation:
        samples = [[], ["a"], ["a", "b"], ["b", "a"], ["a", "a"], [""], ["", "a"]]
    if kind == "list" and "[int]" in annotation:
        samples = [items for items in samples if all(type(v) is int for v in items)]
    values = [samples[0]]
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
                if isinstance(part, ast.UnaryOp) and isinstance(part.op, ast.USub):
                    n = part.operand.value if isinstance(part.operand, ast.Constant) else None
                    n = -n if type(n) in (int, float) else None
                else:
                    n = part.value if isinstance(part, ast.Constant) else None
                if type(n) in (int, float):
                    if kind in ("list", "str") and isinstance(n, int) and 0 <= n <= 128:
                        values.extend(samples[1] * size for size in (n, n + 1, n - 1))
                    elif kind in ("int", "float") and abs(n) < 65536:
                        values.extend([n, n - 1, n + 1])
                if kind == "str" and isinstance(n, str) and len(n) < 128:
                    values.extend([n, n.swapcase(), n + " "])
                if isinstance(part, ast.Constant) and part.value is None:
                    values.append(None)
        if kind == "dict" and isinstance(node, (ast.Subscript, ast.Call)):
            if isinstance(node, ast.Subscript) and getattr(node.value, "id", "") == arg.arg:
                key = node.slice
            elif isinstance(node, ast.Call) and getattr(node.func, "attr", "") == "get" and node.args:
                key = node.args[0]
            else:
                continue
            if isinstance(key, ast.Constant) and isinstance(key.value, str) and len(key.value) < 128:
                values.extend({key.value: v} for v in (1, 0, None, ""))
        if kind == "str" and isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute):
            if getattr(node.func.value, "id", "") == arg.arg and node.args:
                first = node.args[0]
                if isinstance(first, ast.Constant) and type(first.value) is str and len(first.value) <= 64:
                    s = first.value
                    values.extend([s, s + "a", "a" + s, "a" + s + "b"])
    values.extend(samples)
    if arg.annotation is None and (default is None or getattr(default, "value", None) is None):
        values.extend([0, 1, "", "a", " A ", [], [1], [1, 2], {}, {"a": 1}, None, False, True, 0.5])
    return list({encode(v): v for v in values}.values())


def probes(fn, method, lines):
    pos = fn.args.posonlyargs + fn.args.args
    if method and "staticmethod" not in [getattr(d, "id", "") for d in fn.decorator_list]:
        pos = pos[1:]
    kw = fn.args.kwonlyargs
    args = pos + kw
    if len(args) > 24:
        return
    body = sorted(ast.walk(fn), key=lambda n: getattr(n, "lineno", 0) not in lines)
    required = len(pos) - len(fn.args.defaults)
    defaults = [None] * required + fn.args.defaults + fn.args.kw_defaults
    domains = [domain(arg, body, default) for arg, default in zip(args, defaults)]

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
    for i, default in enumerate(defaults):
        if default is not None:
            try:
                baseline[i] = literal(default)
            except (TypeError, ValueError, RecursionError):
                pass
    yield call(baseline, True)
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


def discover(path, lines):
    tree = ast.parse(path.read_bytes())
    functions = {}
    for node in tree.body:
        method = isinstance(node, ast.ClassDef)
        for fn in node.body if method else [node]:
            if not isinstance(fn, FUNCTIONS) or fn.name.startswith("__"):
                continue
            start = min([d.lineno for d in fn.decorator_list] + [fn.lineno])
            if lines and not any(start <= line <= fn.end_lineno for line in lines):
                continue
            name = (node.name + "." if method else "") + fn.name
            functions[name] = fn
    if not functions:
        return []
    examples = {name: [] for name in functions}
    for name, args, kwargs in test_calls(path, functions):
        if len(examples[name]) < 24:
            examples[name].append((args, kwargs))
    results = []
    for name, fn in functions.items():
        unique = {}
        for source, calls in (("test", examples[name]), ("generated", probes(fn, "." in name, lines))):
            for args, kwargs in calls:
                key = encode([args, kwargs])
                if len(key) <= 4096:
                    unique.setdefault(key, dict(args=args, kwargs=kwargs, source=source))
                if len(unique) >= LIMIT:
                    break
        results.append(dict(name=name, inputs=list(unique.values())))
    return results


def load_function(path, name):
    import importlib.util

    # Preserve relative imports for package modules and src/ layouts.
    folder = path.parent
    parts = [] if path.stem == "__init__" else [path.stem]
    while folder != Path.cwd() and (folder / "__init__.py").is_file():
        parts.insert(0, folder.name)
        folder = folder.parent
    sys.path[:0] = [str(folder), str(Path.cwd()), str(Path.cwd() / "src")]
    module_name = ".".join(parts) or "_ci_kit_target"
    if len(parts) > 1:
        __import__(".".join(parts[:-1]))
    if module_name in sys.modules and getattr(sys.modules[module_name], "__file__", None) == str(path):
        module = sys.modules[module_name]
    else:
        spec = importlib.util.spec_from_file_location(module_name, path)
        module = importlib.util.module_from_spec(spec)
        sys.modules[module_name] = module
        spec.loader.exec_module(module)
    if "." not in name:
        return lambda: getattr(module, name)
    owner, attr = name.split(".", 1)
    cls = getattr(module, owner)
    if isinstance(inspect.getattr_static(cls, attr), (staticmethod, classmethod)):
        return lambda: getattr(cls, attr)
    return lambda: getattr(cls(), attr)


def stable(value, depth=0):
    # Avoid repr(), object IDs and arbitrary conversion methods.
    if depth > 16:
        raise ValueError
    if value is None or type(value) in (str, int, bool):
        return value
    if type(value) is float:
        return value if math.isfinite(value) else {"$float": str(value)}
    if type(value) is bytes:
        return {"$bytes": value.hex()}
    if type(value) in (list, tuple, set, frozenset):
        items = [stable(v, depth + 1) for v in value]
        if type(value) is list:
            return items
        if type(value) is not tuple:
            items.sort(key=encode)
        return {"$" + type(value).__name__: items}
    if type(value) is dict:
        if any(type(k) is not str for k in value):
            pairs = [(stable(k, depth + 1), stable(v, depth + 1)) for k, v in value.items()]
            return {"$dict": sorted(pairs, key=encode)}
        items = {k: stable(v, depth + 1) for k, v in value.items()}
        return {"$dict": sorted(items.items())} if any(k.startswith("$") for k in items) else items
    raise TypeError


def evaluate(resolve, case):
    args = case.get("args") or []
    kwargs = case.get("kwargs") or {}
    before = encode(stable([args, kwargs]))
    try:
        fn = resolve()
        if not callable(fn):
            return {"kind": "unsupported"}
    except Exception:
        return {"kind": "unsupported"}
    try:
        result = fn(*args, **kwargs)
        if inspect.iscoroutine(result):
            import asyncio
            result = asyncio.run(result)
    except (Exception, SystemExit) as exc:
        # Messages frequently contain incidental file locations or input data.
        outcome = {"kind": "throw", "value": type(exc).__qualname__}
    else:
        outcome = {"kind": "return", "value": stable(result)}
    after = stable([args, kwargs])
    if before != encode(after):
        outcome["after"] = {"args": after[0], "kwargs": after[1]}
    return outcome


def execute(path, name, inputs):
    resolve = load_function(path, name)
    outcomes = []
    for case in inputs:
        try:
            outcome = evaluate(resolve, case)
            if len(encode(outcome)) > 16384:
                raise ValueError
        except (TypeError, ValueError, RecursionError, OverflowError):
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
