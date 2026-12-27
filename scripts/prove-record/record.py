"""Record bound arguments of one trusted Python function for ci-kit prove."""
import argparse
import inspect
import json
import os
from pathlib import Path
import runpy
import sys
from types import FunctionType

MAX_CALLS = 1024
MAX_BYTES = 4096  # Leaves room for re-escaping in Go's 32 KiB replay format.


def check(value, seen, depth=0):
    """Reject type loss, cycles and shared mutable arguments."""
    if depth > 16:
        raise ValueError
    if value is None or type(value) in (bool, int, float):
        return
    if type(value) is str:
        if len(value) > MAX_BYTES:
            raise ValueError
        return
    if type(value) not in (list, dict) or id(value) in seen or len(value) > MAX_BYTES:
        raise ValueError
    seen.add(id(value))
    if type(value) is dict:
        for key in value:
            if type(key) is not str or len(key) > MAX_BYTES:
                raise ValueError
        value = value.values()
    for item in value:
        check(item, seen, depth + 1)


def capture(frame, path, name):
    code, local = frame.f_code, frame.f_locals
    names = code.co_varnames
    end = code.co_argcount + code.co_kwonlyargcount
    args = [local[n] for n in names[:code.co_argcount]]
    kwargs = {n: local[n] for n in names[code.co_argcount:end]}
    if code.co_flags & inspect.CO_VARARGS:
        args.extend(local[names[end]])
        end += 1
    if code.co_flags & inspect.CO_VARKEYWORDS:
        kwargs.update(local[names[end]])
    case = dict(path=path, function=name, args=args, kwargs=kwargs)
    check(case, set())
    data = bytearray()
    encoder = json.JSONEncoder(ensure_ascii=False, allow_nan=False, separators=(",", ":"))
    for chunk in encoder.iterencode(case):
        data.extend(chunk.encode())
        if len(data) > MAX_BYTES:
            raise ValueError
    return bytes(data)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--target", required=True, help="repository-relative path.py:function")
    parser.add_argument("--output", required=True, help="new private JSONL file")
    parser.add_argument("--limit", type=int, default=96, help="maximum unique calls (1–1024)")
    parser.add_argument("--module", action="store_true", help="run a module as with python -m")
    parser.add_argument("command", help="trusted script path or module name")
    parser.add_argument("args", nargs=argparse.REMAINDER)
    opt = parser.parse_args()
    if os.name != "posix":
        parser.error("private capture requires a POSIX filesystem")
    if not 1 <= opt.limit <= MAX_CALLS:
        parser.error("limit must be between 1 and 1024")
    path, _, name = opt.target.rpartition(":")
    target = Path(path).resolve()
    if (not name.isidentifier() or not target.is_file() or target.suffix != ".py"
            or not target.is_relative_to(Path.cwd()) or target.relative_to(Path.cwd()).as_posix() != path
            or any(c in path for c in "\n\r\\")):
        parser.error("expected a local repository-relative path.py:function")
    try:
        fd = os.open(opt.output, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    except OSError as err:
        parser.error(f"cannot create output: {err.strerror}")

    seen = set()
    skipped = 0
    with os.fdopen(fd, "wb") as stream:
        def profile(frame, event, arg):
            nonlocal skipped
            if event != "call" or frame.f_code.co_name != name or len(seen) >= opt.limit:
                return
            code = frame.f_code
            fn = frame.f_globals.get(name)
            # Reject methods, unrelated functions with the same name, and
            # resumable frames where 'call' can also mean a subsequent resume.
            if (type(fn) is not FunctionType or fn.__code__ is not code or fn.__qualname__ != name
                    or code.co_flags & (inspect.CO_GENERATOR | inspect.CO_COROUTINE | inspect.CO_ASYNC_GENERATOR)
                    or Path(code.co_filename).resolve() != target):
                return
            try:
                data = capture(frame, path, name)
            except (TypeError, ValueError, OverflowError, RecursionError):
                skipped += 1
                return
            if data not in seen:
                stream.write(data + b"\n")
                seen.add(data)

        print("Recording raw arguments. Keep this file and replay commands private.", file=sys.stderr)
        sys.argv = [opt.command, *opt.args]
        sys.path[0] = str(Path.cwd() if opt.module else Path(opt.command).resolve().parent)
        sys.setprofile(profile)
        try:
            if opt.module:
                runpy.run_module(opt.command, run_name="__main__", alter_sys=True)
            else:
                runpy.run_path(opt.command, run_name="__main__")
        finally:
            sys.setprofile(None)
            print(f"Recorded {len(seen)} unique calls, skipped {skipped} unsupported calls.", file=sys.stderr)


if __name__ == "__main__":
    main()
