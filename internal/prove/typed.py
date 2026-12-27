"""Opt-in Python fixture descriptors. Never interpret strings as source."""
import builtins
import contextlib
import re

try:
    import sqlite3
except ImportError:  # Minimal runtimes can still use all other descriptors.
    sqlite3 = None


class InvalidFixture(Exception):
    pass


# Match the standard decorator itself, not just a generator function or an
# arbitrary object with __enter__. Keep the reference before project import.
_context_wrapper = contextlib.contextmanager(lambda: None).__code__


def enter_receiver_context(instance, operation, scope):
    """Bind one explicit public @contextmanager to this isolated receiver."""
    try:
        if type(operation) is not dict or set(operation) != {"function", "args"}:
            raise ValueError
        name = public_name(operation["function"])
        args = operation["args"]
        if type(args) is not list or len(args) > 4:
            raise ValueError
        cls = project_type(type(instance))
        factory = inspect.getattr_static(cls, name, None)
        if (not inspect.isfunction(factory) or factory.__code__ is not _context_wrapper
                or not inspect.isgeneratorfunction(getattr(factory, "__wrapped__", None))
                or factory.__name__ != name or inspect.getattr_static(instance, name, None) is not factory):
            raise ValueError
        manager = factory(instance, *args)
        manager.__enter__()
    except (Exception, SystemExit):
        raise InvalidFixture from None

    def finish():
        try:
            manager.__exit__(None, None, None)
        except (Exception, SystemExit):
            raise InvalidFixture from None

    # A context fixture cannot suppress a target failure or outlive this call.
    scope.callback(finish)


class CallLog:
    def __init__(self):
        self._calls = []

    def _invalid(self):
        # Keep the failure visible if the caller catches the exception.
        self._calls = None
        raise InvalidFixture from None

    def _record(self, entry):
        if self._calls is None or len(self._calls) >= 64:
            self._invalid()
        self._calls.append(entry)

    def snapshot(self):
        if self._calls is None:
            raise InvalidFixture
        return {self._tag: self._calls.copy()}


class InputIterator:
    """Observe consumption without draining unconsumed input."""
    def __init__(self, items):
        self._items = items
        self._position = 0

    def __iter__(self):
        return self

    def __next__(self):
        if self._position >= len(self._items):
            raise StopIteration
        self._position += 1
        return self._items[self._position - 1]

    def snapshot(self):
        return {"$iterator": self._position, "items": stable(self._items)}


class IdentityCallback(CallLog):
    _tag = "$callback"

    def __call__(self, value):
        try:
            self._record(stable(value))
        except Exception:
            self._invalid()
        return value


class FixedClock(CallLog):
    _tag = "$clock"

    def __init__(self, value):
        super().__init__()
        if value.endswith("Z"):
            value = value[:-1] + "+00:00"
        self._instant = datetime.datetime.fromisoformat(value)
        if self._instant.tzinfo is None:
            raise ValueError

    def now(self, tz=None):
        self._record("now")
        return self._instant if tz is None else self._instant.astimezone(tz)

    __call__ = now

    def today(self):
        self._record("today")
        return self._instant.date()

    def time(self):
        self._record("time")
        return self._instant.timestamp()


class CannedResponse:
    def __init__(self, status, text):
        self.status_code = status
        self.text = text

    def json(self):
        return json.loads(self.text)


class CannedHTTP(CallLog):
    _tag = "$http"

    def __init__(self, routes):
        super().__init__()
        if type(routes) is not list or not 1 <= len(routes) <= 16:
            raise ValueError
        self._routes = {}
        for index, route in enumerate(routes):
            if type(route) is not dict or set(route) - {"method", "url", "request_json", "status", "json"}:
                raise ValueError
            method, url, status = route["method"], route["url"], route["status"]
            if not re.fullmatch("[A-Z]{1,16}", method) or not re.fullmatch(r"https?://[^/\s]\S*", url):
                raise ValueError
            if type(status) is not int or not 100 <= status <= 599:
                raise ValueError
            key = method, url, encode(route["request_json"]) if "request_json" in route else None
            if key in self._routes:
                raise ValueError
            self._routes[key] = index, status, json.dumps(route["json"], allow_nan=False, separators=(",", ":"))

    def request(self, method, url, **kwargs):
        # Never fall through to a transport or include actual request data
        # in diagnostics. An unmatched request invalidates even a caught error.
        try:
            if set(kwargs) - {"json"}:
                raise ValueError
            key = method, url, encode(kwargs["json"]) if "json" in kwargs else None
            index, status, text = self._routes[key]
        except Exception:
            self._invalid()
        self._record(index)
        return CannedResponse(status, text)

    def get(self, url, **kwargs):
        return self.request("GET", url, **kwargs)

    def post(self, url, **kwargs):
        return self.request("POST", url, **kwargs)


def sql_name(name):
    if not re.fullmatch("[A-Za-z][A-Za-z0-9_]{0,62}", name):
        raise ValueError
    return '"' + name + '"'


def sqlite_fixture(data, scope):
    if type(data) is not dict or set(data) != {"tables"}:
        raise ValueError
    tables = data["tables"]
    if type(tables) is not dict or not 1 <= len(tables) <= 8:
        raise ValueError
    db = sqlite3.connect(":memory:")
    scope.callback(db.close)
    db.execute("PRAGMA temp_store=MEMORY")
    db.execute("PRAGMA max_page_count=256")
    db.set_authorizer(lambda op, *_: sqlite3.SQLITE_DENY if op == sqlite3.SQLITE_ATTACH else sqlite3.SQLITE_OK)
    remaining = 128
    for name, table in tables.items():
        if type(table) is not dict or set(table) != {"columns", "rows"}:
            raise ValueError
        columns, rows = table["columns"], table["rows"]
        if type(columns) is not list or not 1 <= len(columns) <= 16 or type(rows) is not list:
            raise ValueError
        remaining -= len(rows)
        if remaining < 0 or any(type(row) is not list or len(row) != len(columns) for row in rows):
            raise ValueError
        if any(cell is not None and type(cell) not in (int, float, bool, str) for row in rows for cell in row):
            raise ValueError
        # Only validated identifiers enter SQL. Values are bound scalars.
        names = ",".join(map(sql_name, columns))
        params = ",".join("?" for _ in columns)
        db.execute(f"CREATE TABLE {sql_name(name)} ({names})")
        db.executemany(f"INSERT INTO {sql_name(name)} VALUES ({params})", rows)
    db.commit()

    def snapshot():
        # Bypass project row/text factories when observing the seeded tables.
        cursor = db.cursor()
        cursor.row_factory = None
        old_text = db.text_factory
        result = {}
        remaining = 128
        try:
            db.text_factory = str
            for name in tables:
                rows = []
                for row in cursor.execute(f"SELECT * FROM main.{sql_name(name)} ORDER BY _rowid_ LIMIT 129"):
                    remaining -= 1
                    if remaining < 0 or len(row) > 16:
                        raise ValueError
                    rows.append(stable(list(row)))
                result[name] = rows
        finally:
            db.text_factory = old_text
            cursor.close()
        return {"$sqlite": result}

    return scope.observe(db, snapshot)


class FixtureScope(contextlib.ExitStack):
    """Own resources for one input or explicit setup sequence."""
    def __init__(self):
        super().__init__()
        self.indices = {}
        self.snapshots = []
        self.logs = []

    def observe(self, value, snapshot):
        if len(self.snapshots) >= 16:
            raise ValueError
        self.indices[id(value)] = len(self.snapshots)
        self.snapshots.append(snapshot)
        if isinstance(value, CallLog):
            self.logs.append(value)
        return value


def public_name(name):
    if not isinstance(name, str) or not name.isidentifier() or name.startswith("_"):
        raise ValueError("expected a public identifier")
    return name


def fixture_type(module, name):
    # Only reference a type that is already in scope. Never load a module
    # specified by the input or walk object internals.
    if name in ("str", "bool", "int", "float", "bytes", "list", "dict", "set", "tuple", "object", "frozenset"):
        return getattr(builtins, name)
    if name in ("NoneType", "None"):
        return type(None)
    if name in ("date", "time", "datetime", "timedelta"):
        return getattr(datetime, name)
    if name == "Decimal":
        return decimal.Decimal
    value = module
    parts = name.split(".")
    if len(parts) > 4:
        raise ValueError
    for part in parts:
        value = vars(value)[public_name(part)]
    if not isinstance(value, type):
        raise TypeError
    return value


def project_type(cls):
    # Keep constructor and subclass descriptors inside the current checkout.
    # The directory is an execution boundary only in a disposable sandbox.
    if not isinstance(cls, type):
        raise TypeError
    source = getattr(sys.modules.get(cls.__module__), "__file__", None)
    if not source or not Path(source).resolve().is_relative_to(Path.cwd()):
        raise ValueError
    return cls


def fixture(module, value, scope, depth=0, enums=None):
    if enums is None:
        enums = {}
    if depth > 16:
        raise ValueError

    def convert(x):
        return fixture(module, x, scope, depth + 1, enums)

    if type(value) is list:
        return [convert(v) for v in value]
    if type(value) is not dict:
        return value
    tags = [k for k in value if k.startswith("$")]
    if not tags:
        return {k: convert(v) for k, v in value.items()}
    if len(tags) != 1:
        raise ValueError
    tag = tags[0]
    data = value[tag]
    if tag == "$new" and not set(value) - {tag, "args", "kwargs"}:
        args, kwargs = value.get("args", []), value.get("kwargs", {})
        if type(args) is not list or type(kwargs) is not dict:
            raise ValueError
        if isinstance(data, str):
            cls = project_type(fixture_type(module, data))
        elif type(data) is dict and ("$subclass" in data or "$class" in data):
            cls = convert(data)
        else:
            raise ValueError
        return cls(*convert(args), **convert(kwargs))
    if tag == "$enum" and not set(value) - {tag, "members", "member"}:
        name = public_name(data)
        members = value["members"]
        if not isinstance(members, dict) or not 1 <= len(members) <= 128:
            raise ValueError
        key = name, json.dumps(members)
        if key not in enums:
            enums[key] = enum.Enum(name, {public_name(k): convert(v) for k, v in members.items()})
        return enums[key][public_name(value["member"])] if "member" in value else enums[key]
    if tag == "$class" and not set(value) - {tag, "fields"}:
        fields = {public_name(k): convert(v) for k, v in value.get("fields", {}).items()}
        return type(public_name(data), (), fields)
    if tag == "$subclass" and not set(value) - {tag, "fields"}:
        fields = {public_name(k): convert(v) for k, v in value.get("fields", {}).items()}
        return type("ProveFixture", (project_type(fixture_type(module, data)),), fields)
    if len(value) != 1:
        raise ValueError
    if tag == "$ast":
        return syntax_fixture(data)
    if tag == "$iterator" and type(data) is list and len(data) <= ITERATOR_LIMIT:
        obj = InputIterator(convert(data))
        return scope.observe(obj, obj.snapshot)
    if tag == "$callback" and data == "identity":
        obj = IdentityCallback()
        return scope.observe(obj, obj.snapshot)
    if tag == "$sqlite":
        return sqlite_fixture(data, scope)
    if tag in ("$clock", "$http"):
        obj = FixedClock(data) if tag == "$clock" else CannedHTTP(data)
        return scope.observe(obj, obj.snapshot)
    if tag == "$type":
        return fixture_type(module, data)
    if tag in ("$datetime", "$time", "$date"):
        return getattr(datetime, tag[1:]).fromisoformat(data.replace("Z", "+00:00"))
    if tag == "$timedelta":
        return datetime.timedelta(**data)
    if tag == "$decimal":
        return decimal.Decimal(data)
    if tag == "$bytes":
        return bytes.fromhex(data)
    if tag in ("$tuple", "$set", "$frozenset") and type(data) is list:
        return getattr(builtins, tag[1:])(convert(data))
    if tag == "$literal":
        return data
    raise ValueError("invalid typed descriptor")


def follow_result(result, steps):
    for step in steps:
        if "property" in step:
            result = getattr(result, public_name(step["property"]))
        else:
            method = getattr(result, public_name(step["function"]))
            result = method(*step["args"], **step.get("kwargs", {}))
        if inspect.iscoroutine(result):
            import asyncio
            result = asyncio.run(result)
    return result


def argument_state(args, kwargs, steps, typed, prepare, scope):
    # One opaque fixture must not hide mutations of neighboring values.
    opaque = False

    def snapshot(value, depth=0):
        nonlocal opaque
        if depth > 16:
            raise ValueError
        if id(value) in scope.indices:
            return {"$fixture": scope.indices[id(value)]}
        if type(value) is list:
            return [snapshot(v, depth + 1) for v in value]
        if type(value) is dict and all(type(k) is str for k in value):
            items = {k: snapshot(v, depth + 1) for k, v in value.items()}
            return {"$dict": sorted(items.items())} if any(k.startswith("$") for k in items) else items
        try:
            return stable(value, depth)
        except TypeError:
            if not typed:
                raise
            opaque = True
            return {"$opaque": True}

    state = {"args": snapshot(args), "kwargs": snapshot(kwargs)}
    if scope.snapshots:
        state["fixtures"] = [observe() for observe in scope.snapshots]
    if prepare:
        state["prepare"] = snapshot(prepare)
    if steps:
        state["then"] = snapshot(steps)
    return state, opaque


def typed_examples(fn, method, lines, constants):
    """Infer a small value domain only when an annotation or type test supports it."""
    pos = fn.args.posonlyargs + fn.args.args
    if method and not any(getattr(d, "id", "") == "staticmethod" for d in fn.decorator_list):
        pos = pos[1:]
    params = pos + fn.args.kwonlyargs
    if not params or len(params) > 24:
        return
    body = sorted(itertools.islice(ast.walk(fn), 1024), key=lambda n: getattr(n, "lineno", 0) not in lines)
    kinds = {}
    for p in params:
        annotation = ast.unparse(p.annotation) if p.annotation else ""
        if isinstance(p.annotation, ast.Constant) and isinstance(p.annotation.value, str):
            annotation = p.annotation.value
        leaf = annotation.split("[")[0].split(".")[-1]
        if leaf in ("Iterator", "Iterable"):
            kinds[p.arg] = "iterator"
        if leaf == "Callable":
            kinds[p.arg] = "callback"
        if leaf in ("type", "Type", "datetime", "date", "time", "timedelta", "Decimal", "bytes", "tuple", "Tuple"):
            kinds[p.arg] = leaf.lower()
    for node in body:
        if not isinstance(node, ast.Call) or not isinstance(node.func, ast.Name) or len(node.args) != 2:
            continue
        first, second = node.args
        if node.func.id == "issubclass" and isinstance(first, ast.Name):
            kinds.setdefault(first.id, "type")
        if node.func.id == "isinstance" and isinstance(first, ast.Name):
            leaf = ast.unparse(second).split(".")[-1]
            if leaf in ("type", "datetime", "date", "time", "timedelta", "Decimal", "bytes", "tuple"):
                kinds.setdefault(first.id, leaf.lower())
    if not any(p.arg in kinds for p in params):
        return
    samples = {
        "type": ["int", "str", "bool", "float", "bytes", "list", "dict", "tuple", "NoneType"],
        "date": ["2000-02-29", "1970-01-01", "2024-12-31"],
        "datetime": ["2000-02-29T23:59:59.999999", "1970-01-01T00:00:00Z", "2024-12-31T23:59:59-05:00"],
        "time": ["00:00:00", "12:30:00", "23:59:59.999999"],
        "timedelta": [{"seconds": 0}, {"microseconds": -1}, {"days": 1}],
        "decimal": ["0", "0.10", "-1.25", "1.005", "999.995"],
        "bytes": ["", "00", "ff", "610062", "c3a9"],
        "tuple": [[], [0], [1, 2], ["a", "b"]],
        "iterator": [[], [1], [0, 1, 1, 2], ["a", "b", "a"]],
        "callback": ["identity"],
    }
    # Retain branch-guided values for the other arguments. Keep literal
    # dictionaries literal when another parameter enables descriptor decoding.
    seeds = list(itertools.islice(branch_probes(fn, method, lines, constants), 4))
    seeds.extend(itertools.islice(probes(fn, method, lines, constants), 5))
    for i in range(min(16, max(len(seeds), max(len(samples[k]) for k in kinds.values())))):
        if not seeds:
            break
        args, kw = seeds[i % len(seeds)]
        def pick(p, value):
            kind = kinds.get(p.arg)
            if not kind:
                return {"$literal": value} if isinstance(value, (list, dict)) else value
            domain = samples[kind]
            return {"$" + kind: domain[i % len(domain)]}
        yield ([pick(p, v) for p, v in zip(pos, args)],
               {p.arg: pick(p, kw[p.arg]) for p in fn.args.kwonlyargs if p.arg in kw})
