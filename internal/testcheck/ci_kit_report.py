"""Writes one JSON object per pytest result for ci-kit test-check.

Whole files are collected and then narrowed here. Naming tests on the command
line would make pytest run nothing when it does not collect one of them.
"""
import inspect
import json
import os
import sys

import pytest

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
        _write(path=key[0], name=key[1], when=report.when, outcome=report.outcome, message=message, where=where)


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
