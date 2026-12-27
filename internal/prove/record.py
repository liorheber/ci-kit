"""Capture JSON arguments from one successful base workload."""
import functools
import inspect
import json
import os
import runpy
import sys
import weakref
from pathlib import Path
from types import FunctionType, GetSetDescriptorType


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


def snapshot(case, references):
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

    receivers, owners, pending = {}, {}, set()
    unsupported = (TypeError, ValueError, OverflowError, RecursionError)

    def remember(obj, descriptor):
        # Keep state local to the recorder. Never add bookkeeping attributes
        # to the workload, call its equality/hash methods, or emit its fields.
        state = snapshot(vars(obj), {})
        key = id(obj)
        if pending or key in receivers or len(receivers) >= 1024:
            raise ValueError
        ref = weakref.ref(obj, lambda _: receivers.pop(key, None))
        receivers[key] = (ref, descriptor, state)
        if sequence:
            pending.add(key)

    def constructor(cls, init):
        @functools.wraps(init)
        def recorded(*args, **kwargs):
            nonlocal depth, skipped
            if depth or not args or type(args[0]) is not cls:
                return init(*args, **kwargs)
            obj = args[0]
            descriptor = None
            try:
                if vars(obj):  # explicit reinitialization of a live object
                    raise ValueError
                # Freeze before __init__ can mutate its arguments.
                descriptor = snapshot(dict(args=list(args[1:]), kwargs=kwargs),
                                      references if sequence else {})
            except unsupported:
                skipped += 1
            depth += 1
            try:
                result = init(*args, **kwargs)
            except BaseException:
                skipped += 1
                raise
            finally:
                depth -= 1
            if descriptor is not None:
                try:
                    remember(obj, descriptor)
                except unsupported:
                    skipped += 1
            return result
        return recorded

    def bind(fn, cls, kind, args, refs):
        if kind is classmethod:
            if not args or args[0] is not cls:
                raise ValueError
            return fn.__qualname__, args[1:]
        if kind is not FunctionType:
            return fn.__qualname__, args
        if not args or type(args[0]) is not cls:
            raise ValueError
        obj = args[0]
        key = id(obj)
        # A standalone replay constructs a fresh instance. Only a sequence
        # can faithfully revisit an existing receiver.
        entry = receivers.get(key) if sequence else receivers.pop(key, None)
        if entry is None or entry[0]() is not obj:
            raise ValueError
        ref, descriptor, state = entry
        fields = {}
        if snapshot(vars(obj), fields) != state:
            raise ValueError
        # A method argument aliasing a field would become a copy on replay.
        refs.update(fields)
        if sequence:
            pending.discard(key)
            # The replay session caches instances by constructor arguments.
            # Two distinct instances cannot share a key, even after GC.
            if owners.setdefault((cls, descriptor), ref) is not ref:
                raise ValueError
        return cls.__name__ + "()." + fn.__name__, (json.loads(descriptor), *args[1:])

    def wrap(fn, path, cls=None, kind=None):
        # A call frame has already bound defaults. Wrap at module return,
        # before "from ... import ..." binds a reference in the workload.
        @functools.wraps(fn)
        def recorded(*args, **kwargs):
            nonlocal skipped, limited, depth
            if depth and (sequence or cls is not None):
                return fn(*args, **kwargs)
            try:
                refs = references if sequence else {}
                name, pos = bind(fn, cls, kind, args, refs)
                if pending:
                    # Replaying would move a constructor past another call.
                    raise ValueError
                data = snapshot(dict(path=path, function=name, args=list(pos), kwargs=kwargs), refs)
            except unsupported:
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
                if sequence and kind is FunctionType and args:
                    key = id(args[0])
                    entry = receivers.pop(key, None)
                    if entry is not None:
                        try:
                            receivers[key] = (*entry[:2], snapshot(vars(args[0]), {}))
                        except unsupported:
                            pass  # No further calls can reuse this receiver.
        return recorded

    def local(fn, name, filename):
        return (type(fn) is FunctionType and fn.__qualname__ == name
                and fn.__name__ == fn.__code__.co_name == name.rsplit(".", 1)[-1]
                and fn.__code__.co_filename == filename
                and not fn.__code__.co_flags & (inspect.CO_GENERATOR | inspect.CO_COROUTINE | inspect.CO_ASYNC_GENERATOR))

    def instrument(cls, path, filename):
        members = vars(cls)
        init = members.get("__init__", object.__init__)
        simple = (cls.__base__ is object and "__new__" not in members
                  and "__getattribute__" not in members
                  and type(members.get("__dict__")) is GetSetDescriptorType
                  and (init is object.__init__ or local(init, cls.__name__ + ".__init__", filename)))
        methods = False
        for name, member in list(members.items()):
            if name.startswith("_"):
                continue
            kind = type(member)
            if kind is staticmethod or kind is classmethod:
                fn = member.__func__
            elif simple and sequence and kind is property:
                fn = member.fget
            elif simple and kind is FunctionType:
                fn = member
            else:
                continue
            if not local(fn, cls.__name__ + "." + name, filename):
                continue
            # Record a property read as its own receiver call. A sequence
            # then replays preceding mutations before reading the value.
            if kind in (FunctionType, property):
                methods = True
                wrapped = wrap(fn, path, cls, FunctionType)
                setattr(cls, name, member.getter(wrapped) if kind is property else wrapped)
            else:
                setattr(cls, name, kind(wrap(fn, path, cls, kind)))
        if methods:
            cls.__init__ = constructor(cls, init)

    def profile(frame, event, arg):
        nonlocal skipped
        code = frame.f_code
        path = files.get(code.co_filename)
        if path is None:
            return
        if event == "return" and code.co_name == "<module>":
            for name, fn in list(frame.f_globals.items()):
                if local(fn, name, code.co_filename):
                    frame.f_globals[name] = wrap(fn, path)
                elif (type(fn) is type and fn.__qualname__ == fn.__name__ == name
                      and fn.__module__ == frame.f_globals.get("__name__")):
                    instrument(fn, path, code.co_filename)
        elif (event == "call" and not depth and not code.co_name.startswith("<")
              and code.co_flags & inspect.CO_NEWLOCALS):
            # A class body also receives a profiler call event on import.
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
    skipped += len(pending)
    with os.fdopen(output, "wb") as f:
        f.write(b'{"calls":[' + b",".join(calls) + b'],"skipped":%d,"limited":' % skipped)
        f.write(b'true}' if limited else b'false}')


main()
