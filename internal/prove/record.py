"""Capture JSON arguments from one successful base workload."""
import functools
import inspect
import json
import os
import runpy
import sys
from pathlib import Path
from types import FunctionType


def check(value, seen, depth=0):
    # Do not silently coerce tuples, non-string keys or shared mutable objects.
    if depth > 16:
        raise ValueError
    if value is None or type(value) in (bool, int, float):
        return
    if type(value) is str and len(value) <= 4096:
        return
    if type(value) not in (dict, list) or id(value) in seen or len(value) > 4096:
        raise ValueError
    seen[id(value)] = value
    if type(value) is dict:
        if any(type(k) is not str or len(k) > 4096 for k in value):
            raise ValueError
        value = value.values()
    for item in value:
        check(item, seen, depth + 1)


def capture(path, name, args, kwargs, references):
    case = dict(path=path, function=name, args=list(args), kwargs=kwargs)
    check(case, references)
    parts = bytearray()
    for chunk in json.JSONEncoder(allow_nan=False, separators=(",", ":")).iterencode(case):
        parts.extend(chunk.encode("ascii"))
        if len(parts) > 4096:
            raise ValueError
    return bytes(parts)


def main():
    request = json.load(sys.stdin)
    files = {str(Path(p).resolve()): p for p in request["files"]}
    calls, counts, seen = [], {}, set()
    sequence = request["sequence"]
    references = {}
    depth = 0
    skipped, limited = 0, False

    def wrap(fn, path):
        # A call frame has already bound defaults. Wrap at module return,
        # before "from ... import ..." binds a reference in the workload.
        @functools.wraps(fn)
        def recorded(*args, **kwargs):
            nonlocal skipped, limited, depth
            if sequence and depth:
                return fn(*args, **kwargs)
            try:
                data = capture(path, fn.__name__, args, kwargs, references if sequence else {})
            except (TypeError, ValueError, OverflowError, RecursionError):
                skipped += 1
            else:
                if sequence or data not in seen:
                    if len(calls) >= 1024 or counts.get(fn, 0) >= request["limit"]:
                        limited = True
                    else:
                        seen.add(data)
                        calls.append(data)
                        counts[fn] = counts.get(fn, 0) + 1
            depth += 1
            try:
                return fn(*args, **kwargs)
            finally:
                depth -= 1
        return recorded

    def profile(frame, event, arg):
        nonlocal skipped
        code = frame.f_code
        path = files.get(code.co_filename)
        if path is None:
            return
        if event == "return" and code.co_name == "<module>":
            for name, fn in list(frame.f_globals.items()):
                if (type(fn) is FunctionType and fn.__qualname__ == fn.__name__ == name
                        and fn.__code__.co_filename == code.co_filename
                        and not fn.__code__.co_flags & (inspect.CO_GENERATOR | inspect.CO_COROUTINE | inspect.CO_ASYNC_GENERATOR)):
                    frame.f_globals[name] = wrap(fn, path)
        elif event == "call" and not depth and not code.co_name.startswith("<"):
            skipped += 1

    output = os.dup(1)
    with open(os.devnull, "w") as sink:
        os.dup2(sink.fileno(), 1)
    path = str(Path(request["path"]).resolve(strict=True))
    sys.path[:0] = [str(Path.cwd()), str(Path.cwd() / "src")]
    sys.argv = [path]
    sys.setprofile(profile)
    try:
        if request["pytest"]:
            import pytest
            if pytest.main(["-q", "-p", "no:cacheprovider", path]):
                raise RuntimeError("base pytest failed")
        else:
            sys.path.insert(0, str(Path(path).parent))
            runpy.run_path(path, run_name="__main__")
    except SystemExit as exc:
        if exc.code not in (None, 0):
            raise
    finally:
        sys.setprofile(None)
    with os.fdopen(output, "wb") as f:
        f.write(b'{"calls":[' + b",".join(calls) + b'],"skipped":%d,"limited":' % skipped)
        f.write(b'true}' if limited else b'false}')


main()
