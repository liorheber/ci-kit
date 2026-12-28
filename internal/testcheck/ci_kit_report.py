"""Writes one JSON object per pytest result for ci-kit test-check.

Whole files are collected and then narrowed here. Naming tests on the command
line would make pytest run nothing when it does not collect one of them.
"""
import builtins
import inspect
import json
import os
import sys
import types

import pytest

# On the old code, a name that the change added becomes a stand-in. Importing or
# storing it is fine, so the other tests in a file still run. Using it raises.
# The error is not an Exception, so pytest.raises(Exception) cannot absorb it.
_old = {}
_touched = []


class NotInOldCodeError(BaseException):
    pass


def _use(name):
    _touched.append(name)
    raise NotInOldCodeError(name)


class NotInOldCode:
    def __init__(self, name):
        object.__setattr__(self, "_name", name)

    def __getattr__(self, key):
        # Python and pytest look at private and dunder names of any object.
        if key.startswith(("_", "pytest")):
            raise AttributeError(key)
        _use(self._name)

    def __repr__(self):
        return "NotInOldCode: " + self._name

    def __mro_entries__(self, bases):
        name = self._name
        return (type("NotInOldCode", (), {"__new__": lambda cls, *a, **k: _use(name)}),)


for _name in (
    "call eq ne lt le gt ge hash bool len iter next contains getitem setitem delitem setattr str format bytes int float "
    "complex index enter exit aenter aexit await aiter anext fspath instancecheck subclasscheck neg pos abs invert round "
    "add radd sub rsub mul rmul truediv rtruediv floordiv rfloordiv mod rmod pow rpow and rand or ror xor rxor lshift "
    "rlshift rshift rrshift matmul rmatmul divmod rdivmod"
).split():
    setattr(NotInOldCode, "__%s__" % _name, lambda self, *a, **k: _use(self._name))


class _NewModule:
    """What "from new_module import name" reads from."""

    def __getattr__(self, key):
        if key.startswith("__"):
            raise AttributeError(key)
        return NotInOldCode(key)


class _OldModule(types.ModuleType):
    def __getattr__(self, key):
        if key in _old["names"]:
            return NotInOldCode(key)
        raise AttributeError("module %r has no attribute %r" % (self.__name__, key))

    def __setattr__(self, key, value):
        # Patching a constant that does not exist yet would do nothing.
        if key in _old["names"] and key not in self.__dict__ and not isinstance(value, types.ModuleType):
            _use(key)
        super().__setattr__(key, value)


def _patch(module):
    if type(module) is types.ModuleType:
        name = getattr(module, "__file__", None)
        if isinstance(name, str) and os.path.realpath(name).startswith(_old["root"]) and "site-packages" not in name:
            module.__class__ = _OldModule


def _is_new(name):
    path = "/" + name.replace(".", "/")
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
            _old["names"].add(error.name.split(".")[-1])
            module = real(top, globals, locals, (), level)
        sweep()
        _patch(module)
        return module

    builtins.__import__ = load


_nodes = {}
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
    del _touched[:]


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
        _write(path=key[0], name=key[1], when=report.when, outcome=report.outcome, message=message, where=where, touched=(_touched or [""])[0])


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
    _old.update(root=os.path.realpath(_data["root"]) + os.sep, names=set(_data["names"] or []), added=_data["added"] or [],
                tests={os.path.realpath(name) for name in _data["tests"] or []})
    _follow_imports()
