"""Writes one JSON object per pytest result for ci-kit test-check.

Whole files are collected and then narrowed here. Naming tests on the command
line would make pytest run nothing when it does not collect one of them.
"""
import builtins
import functools
import importlib.machinery
import inspect
import json
import os
import sys
import types

import pytest

# On the old code, a name that the change added becomes a stand-in. Importing,
# storing or calling it while pytest collects a file gives another stand-in, so
# the other tests in the file still run. Using it inside a test raises. The
# error is not an Exception, so pytest.raises(Exception) cannot absorb it.
_old = {}
_touched = []
_running = False


class NotInOldCodeError(BaseException):
    pass


def _fail(name):
    _touched.append(name)
    raise NotInOldCodeError(name)


def _use(name):
    if _running:
        _fail(name)
    return NotInOldCode(name)


class NotInOldCode:
    def __init__(self, name):
        object.__setattr__(self, "_name", name)

    @property
    def __class__(self):
        # assertRaises and isinstance look here to see whether this is a class.
        if _running:
            _fail(self._name)
        return NotInOldCode

    def __getattr__(self, key):
        # Python and pytest look at private and dunder names of any object.
        if key.startswith(("_", "pytest")):
            raise AttributeError(key)
        return _use(self._name)

    def __call__(self, *args, **kwargs):
        name = self._name
        if not _running and len(args) == 1 and not kwargs and type(args[0]) is types.FunctionType:
            # A new decorator. Keep the test, which fails once it runs.
            @functools.wraps(args[0])
            def held(*args, **kwargs):
                _fail(name)

            return held
        return _use(name)

    def __repr__(self):
        return "NotInOldCode: " + self._name

    def __hash__(self):
        if _running:
            _fail(self._name)
        return id(self)

    def __iter__(self):
        # parametrize("mode", Mode) gets one case.
        if not _running and sys._getframe(1).f_globals.get("__name__", "").startswith("_pytest"):
            return iter([self])
        _fail(self._name)

    def __mro_entries__(self, bases):
        name = self._name
        return (type("NotInOldCode", (), {"__new__": lambda cls, *a, **k: _use(name)}),)


# These can give another stand-in. The rest must return a real value.
for _name in (
    "eq ne lt le gt ge getitem setitem delitem setattr enter aenter neg pos abs invert round "
    "add radd sub rsub mul rmul truediv rtruediv floordiv rfloordiv mod rmod pow rpow and rand or ror xor rxor lshift "
    "rlshift rshift rrshift matmul rmatmul divmod rdivmod"
).split():
    setattr(NotInOldCode, "__%s__" % _name, lambda self, *a, **k: _use(self._name))
for _name in (
    "bool len next contains str format bytes int float complex index exit aexit await aiter anext fspath instancecheck subclasscheck"
).split():
    setattr(NotInOldCode, "__%s__" % _name, lambda self, *a, **k: _fail(self._name))


class _NewModule:
    """What "from new_module import name" reads from."""

    def __getattr__(self, key):
        if key.startswith("__"):
            raise AttributeError(key)
        return NotInOldCode(key)


def _folder(module):
    return [os.path.realpath(path) for path in getattr(module, "__path__", None) or []]


@functools.lru_cache(None)
def _product(filename):
    """The old code itself never sees a stand-in."""
    path = os.path.realpath(filename)
    return path.startswith(_old["root"]) and "site-packages" not in path and path not in _old["tests"]


@functools.lru_cache(None)
def _forwards(filename):
    try:
        with open(filename, encoding="utf-8") as source:
            return "import *" in source.read()
    except (OSError, ValueError):
        return False


def _lacks(module, key):
    """Whether the change added this name to this module."""
    if key.startswith("__"):
        return False
    filename = module.__dict__.get("__file__") or ""
    path = os.path.realpath(filename)[len(_old["root"]):].replace(os.sep, "/") if filename else ""
    if key in _old["names"].get(path, ()):
        found = True
    elif any(_is_new(os.path.join(folder, key)[len(_old["root"]):].replace(os.sep, "/")) for folder in _folder(module)):
        return True
    else:
        found = key in _old["every"] and bool(filename) and _forwards(filename)
    # The old code can have a submodule of that name that nothing imported yet.
    return found and not (_folder(module) and importlib.machinery.PathFinder.find_spec(module.__name__ + "." + key, _folder(module)))


class _OldModule(types.ModuleType):
    def __getattr__(self, key):
        caller = sys._getframe(1).f_code.co_filename
        if not caller.startswith("<frozen importlib") and not _product(caller) and _lacks(self, key):
            if _running:
                _touched.append(key)
            return NotInOldCode(key)
        raise AttributeError("module %r has no attribute %r" % (self.__name__, key))

    def __setattr__(self, key, value):
        # Patching a constant that does not exist yet would do nothing.
        if key not in self.__dict__ and not isinstance(value, types.ModuleType) and _lacks(self, key):
            _fail(key)
        super().__setattr__(key, value)


@functools.lru_cache(None)
def _in_test(filename):
    return os.path.realpath(filename) in _old["tests"]


class _Later:
    """A class member that the change added. Only tests see the stand-in."""

    def __init__(self, name):
        self.name = name

    def __get__(self, instance, owner=None):
        if _in_test(sys._getframe(1).f_code.co_filename):
            if _running:
                _touched.append(self.name)
            return NotInOldCode(self.name)
        raise AttributeError("type object %r has no attribute %r" % (getattr(owner, "__name__", owner), self.name))


def _widen(cls, names):
    methods = {name[:-2] for name in names if name.endswith("()") and not hasattr(cls, name[:-2])}
    for name in names:
        if not name.endswith("()") and not name.startswith("__") and not hasattr(cls, name):
            type.__setattr__(cls, name, _Later(name))
    if not methods or hasattr(cls, "__getattr__"):
        return

    def missing(self, key):
        if key in methods and _in_test(sys._getframe(1).f_code.co_filename):
            if _running:
                _touched.append(key)
            return NotInOldCode(key)
        raise AttributeError("%r object has no attribute %r" % (type(self).__name__, key))

    type.__setattr__(cls, "__getattr__", missing)


def _widen_classes():
    for module in list(sys.modules.values()) if _old["members"] else []:
        filename = isinstance(module, _OldModule) and module.__dict__.get("__file__")
        if filename:
            path = os.path.realpath(filename)[len(_old["root"]):].replace(os.sep, "/")
            for owner, names in _old["members"].pop(path, {}).items():
                cls = module.__dict__.get(owner)
                if isinstance(cls, type):
                    try:
                        _widen(cls, names)
                    except (AttributeError, TypeError):
                        pass


def _patch(module):
    if type(module) is types.ModuleType:
        name = getattr(module, "__file__", None) or (_folder(module) or [None])[0]
        if isinstance(name, str) and os.path.realpath(name).startswith(_old["root"]) and "site-packages" not in name:
            module.__class__ = _OldModule


def _is_new(name):
    path = "/" + name.replace(".", "/").strip("/")
    return any(("/" + added).endswith((path + ".py", path + "/__init__.py")) or path + "/" in "/" + added for added in _old["added"])


def _follow_imports():
    real, seen = builtins.__import__, [0]

    def sweep():
        if len(sys.modules) != seen[0]:
            modules = list(sys.modules.values())
            for module in modules[seen[0] if len(modules) > seen[0] else 0:]:
                _patch(module)
            seen[0] = len(modules)

    def load(name, globals=None, locals=None, fromlist=(), level=0):
        try:
            module = real(name, globals, locals, fromlist, level)
        except ModuleNotFoundError as error:
            user = (globals or {}).get("__file__")
            if not error.name or not user or os.path.realpath(user) not in _old["tests"] or not _is_new(error.name):
                raise
            if fromlist:
                return _NewModule()
            top, _, rest = name.partition(".")
            if not rest or error.name == top:
                return NotInOldCode(name)
            module = real(top, globals, locals, (), level)
        sweep()
        _patch(module)
        # Every class is complete once an import in a test file returns.
        if _in_test((globals or {}).get("__file__") or ""):
            _widen_classes()
        return module

    builtins.__import__ = load


def _mentions(code, values):
    """The first stand-in that a test's own code names."""
    for name in code.co_names:
        if type(values.get(name)) is NotInOldCode:
            return name
    for inner in code.co_consts:
        if isinstance(inner, types.CodeType) and _mentions(inner, values):
            return _mentions(inner, values)
    return ""


def _given(item):
    """A stand-in among a test's parameters. "status is PAID" never touches it."""
    for value in getattr(getattr(item, "callspec", None), "params", {}).values():
        for part in value if type(value) in (list, tuple) else [value]:
            if type(part) is NotInOldCode:
                return repr(part).split(": ")[1]
    return ""


_nodes = {}
_uses = {}
_broken = set()
_root = ""


def _write(**event):
    with open(os.environ["CI_KIT_REPORT"], "a", encoding="utf-8") as report:
        report.write(json.dumps(event) + "\n")


def _message(report):
    crash = getattr(report.longrepr, "reprcrash", None)
    if crash is not None:
        # A crash inside a library belongs to the project code that called it.
        where = crash.path
        for entry in getattr(getattr(report.longrepr, "reprtraceback", None), "reprentries", []):
            path = getattr(getattr(entry, "reprfileloc", None), "path", None)
            if path:
                path = os.path.realpath(os.path.join(_root, path))
                if path.startswith(os.path.realpath(_root) + os.sep) and "site-packages" not in path:
                    where = path
        return crash.message, where
    # A failed import only has the formatted trace. The last "E" line names it.
    lines = [line[1:].strip() for line in str(report.longrepr or "").splitlines() if line.startswith("E ")]
    text = lines[-1] if lines else str(report.longrepr or "")
    return text, ""


def _defined(item):
    """Where a method is written. A mixin's tests run under the class using it."""
    function = inspect.unwrap(getattr(item, "function", None) or (lambda: None))
    code = getattr(function, "__code__", None)
    name = getattr(function, "__qualname__", "")
    if code is None or "<" in name:
        return None
    return (os.path.realpath(code.co_filename), name.replace(".", "::"))


def pytest_configure(config):
    global _root
    _root = str(getattr(config, "rootpath", None) or config.rootdir)


def pytest_runtest_logstart(nodeid, location):
    global _running
    _running = True
    del _touched[:]


def pytest_runtest_logfinish(nodeid, location):
    global _running
    _running = False


@pytest.hookimpl(tryfirst=True)
def pytest_collection_modifyitems(config, items):
    with open(os.environ["CI_KIT_WANTED"], encoding="utf-8") as file:
        wanted = {tuple(entry) for entry in json.load(file)["tests"]}
    keep, drop, seen = [], [], set()
    for item in items:
        names = [node.name for node in item.listchain() if isinstance(node, pytest.Class)]
        names.append(getattr(item, "originalname", None) or item.name.split("[")[0])
        key = (str(getattr(item, "path", None) or item.fspath), "::".join(names))
        if key not in wanted:
            key = _defined(item)
        if key in wanted:
            seen.add(key)
            _nodes[item.nodeid] = key
            function = inspect.unwrap(getattr(item, "function", None) or (lambda: None))
            if _old and isinstance(function, types.FunctionType):
                _uses[item.nodeid] = _mentions(function.__code__, function.__globals__) or _given(item)
            keep.append(item)
        else:
            drop.append(item)
    if drop:
        config.hook.pytest_deselected(items=drop)
        items[:] = keep
    for path, name in wanted - seen:
        if path not in _broken:
            _write(path=path, name=name, when="uncollected")


def pytest_runtest_logreport(report):
    key = _nodes.get(report.nodeid)
    if key and (report.when == "call" or report.outcome != "passed"):
        message, where = _message(report)
        where = os.path.realpath(os.path.join(_root, where)) if where else ""
        touched = (_touched or [""])[0]
        if report.outcome == "passed":
            # "status is PAID", callable(new) and "new is not None" hold for a stand-in too.
            touched = touched or _uses.get(report.nodeid, "")
        _write(path=key[0], name=key[1], when=report.when, outcome=report.outcome, message=message, where=where, touched=touched)


def pytest_collectreport(report):
    if report.outcome != "passed":
        path = os.path.normpath(os.path.join(_root, report.nodeid.split("::")[0]))
        _broken.add(path)
        _write(path=path, when="collect", outcome=report.outcome, message=_message(report)[0])


def pytest_sessionfinish(session):
    # An old revision that loads modules from the checkout is testing new code.
    root = os.path.realpath(os.environ["CI_KIT_CHECKOUT"]) + os.sep
    skip = os.path.realpath(sys.prefix) + os.sep
    with open(os.environ["CI_KIT_WANTED"], encoding="utf-8") as file:
        changed = json.load(file)["changed"]
    leaks = []
    for module in list(sys.modules.values()):
        name = getattr(module, "__file__", None)
        if not isinstance(name, str):
            continue
        name = os.path.realpath(name)
        if name.startswith(root) and not name.startswith(skip) and "site-packages" not in name:
            leaks.append(os.path.relpath(name, root))
        elif "site-packages" in name:
            # "pip install ." leaves a copy of the new code there.
            installed = name.split("site-packages" + os.sep)[-1].replace(os.sep, "/")
            leaks += [path for path in changed if path == installed or path.endswith("/" + installed)]
    _write(leaks=sorted(leaks)[:5])


with open(os.environ["CI_KIT_WANTED"], encoding="utf-8") as _file:
    _data = json.load(_file).get("old")
if _data:
    _old.update(root=os.path.realpath(_data["root"]) + os.sep, members=_data["members"] or {}, names=_data["names"] or {}, every={name for names in (_data["names"] or {}).values() for name in names}, added=_data["added"] or [],
                tests={os.path.realpath(name) for name in _data["tests"] or []})
    _follow_imports()
