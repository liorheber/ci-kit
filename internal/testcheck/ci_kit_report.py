"""Writes one JSON object per pytest result for ci-kit test-check.

Whole files are collected and then narrowed here. Naming tests on the command
line would make pytest run nothing when it does not collect one of them.
"""
import json
import os
import sys

import pytest

_nodes = {}
_root = ""


def _write(**event):
    with open(os.environ["CI_KIT_REPORT"], "a", encoding="utf-8") as report:
        report.write(json.dumps(event) + "\n")


def _message(report):
    crash = getattr(report.longrepr, "reprcrash", None)
    if crash is not None:
        return crash.message
    # A failed import only has the formatted trace. The last "E" line names it.
    lines = [line[1:].strip() for line in str(report.longrepr or "").splitlines() if line.startswith("E ")]
    text = lines[-1] if lines else str(report.longrepr or "")
    return text


def pytest_configure(config):
    global _root
    _root = str(getattr(config, "rootpath", None) or config.rootdir)


@pytest.hookimpl(tryfirst=True)
def pytest_collection_modifyitems(config, items):
    with open(os.environ["CI_KIT_WANTED"], encoding="utf-8") as file:
        wanted = {tuple(entry) for entry in json.load(file)}
    keep, drop = [], []
    for item in items:
        names = [node.name for node in item.listchain() if isinstance(node, pytest.Class)]
        names.append(getattr(item, "originalname", None) or item.name.split("[")[0])
        key = (str(getattr(item, "path", None) or item.fspath), "::".join(names))
        if key in wanted:
            _nodes[item.nodeid] = key
            keep.append(item)
        else:
            drop.append(item)
    if drop:
        config.hook.pytest_deselected(items=drop)
        items[:] = keep


def pytest_runtest_logreport(report):
    key = _nodes.get(report.nodeid)
    if key and (report.when == "call" or report.outcome != "passed"):
        _write(path=key[0], name=key[1], when=report.when, outcome=report.outcome, message=_message(report))


def pytest_collectreport(report):
    if report.outcome != "passed":
        path = os.path.normpath(os.path.join(_root, report.nodeid.split("::")[0]))
        _write(path=path, when="collect", outcome=report.outcome, message=_message(report))


def pytest_sessionfinish(session):
    # An old revision that loads modules from the checkout is testing new code.
    root = os.path.realpath(os.environ["CI_KIT_CHECKOUT"]) + os.sep
    skip = os.path.realpath(sys.prefix) + os.sep
    leaks = []
    for module in list(sys.modules.values()):
        name = getattr(module, "__file__", None)
        if not isinstance(name, str):
            continue
        name = os.path.realpath(name)
        if name.startswith(root) and not name.startswith(skip) and "site-packages" not in name:
            leaks.append(os.path.relpath(name, root))
    _write(leaks=sorted(leaks)[:5])
