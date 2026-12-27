# Embedded with python.py and branches.py. Discovery never compiles or
# evaluates a project regex. Only actual replay can confirm a candidate.


def _outside_class(body):
    # A small alphabet suffices for common delimiters and excluded ranges.
    # Give up on unsupported escapes instead of running a project expression.
    alphabet = "a1A0- /_!é"
    remaining = set(alphabet)
    classes = {"s": str.isspace, "d": str.isdecimal, "w": lambda c: c == "_" or c.isalnum()}
    i = 0
    while i < len(body):
        char = body[i]
        i += 1
        if char == "\\":
            if i == len(body):
                return
            char = body[i]
            i += 1
            if char.lower() in classes:
                test = classes[char.lower()]
                remaining.difference_update(c for c in alphabet if test(c) == char.islower())
                continue
            if char.isalnum() and char not in "nrt":
                return
        elif i + 1 < len(body) and body[i] == "-":
            end = body[i + 1]
            if end == "\\" or char > end:
                return
            remaining.difference_update(c for c in alphabet if char <= c <= end)
            i += 2
            continue
        remaining.discard(char)
    return next((c for c in alphabet if c in remaining), None)


def _pattern_sample(pattern, longer):
    """Read a small regex subset once, choosing one path without backtracking."""
    if not isinstance(pattern, str) or len(pattern) > 128:
        return None
    i, text, first, stack = 0, "", None, []
    escapes = {"d": "1", "w": "a", "s": " ", "D": "a", "S": "a", "W": "-"}
    while i < len(pattern):
        token = pattern[i]
        i += 1
        if token in "^$":
            continue
        if token == "|":
            # Pick the first or last alternative, never a Cartesian product.
            if first is None:
                first = text
            text = ""
            continue
        if token == "(":
            # Include positive assertion text as surrounding context, even
            # though it is not consumed. For negative assertions try both
            # the empty boundary and a subject that violates the guard.
            assertion = next((op for op in ("?<=", "?<!", "?=", "?!")
                              if pattern.startswith(op, i)), None)
            if assertion:
                i += len(assertion)
            elif pattern.startswith("?", i) and i + 1 < len(pattern) and pattern[i + 1] in "aiLmsux":
                i += 1
                while i < len(pattern) and pattern[i] in "aiLmsux":
                    i += 1
                if pattern.startswith(")", i):
                    i += 1
                    continue
                if not pattern.startswith(":", i):
                    return None
                i += 1
            elif pattern.startswith("?:", i):
                i += 2
            elif pattern.startswith("?P<", i):
                end = pattern.find(">", i)
                if end < 0:
                    return None
                i = end + 1
            stack.append((text, first, assertion))
            text, first = "", None
            continue
        if token == ")":
            if not stack:
                return None
            token = text if longer or first is None else first
            text, first, assertion = stack.pop()
            if assertion in ("?!", "?<!") and not longer:
                token = ""
        elif token == ".":
            token = "a"
        elif token == "[":
            end = pattern.find("]", i)
            if end <= i or pattern[end - 1] == "\\":
                return None
            token = pattern[i]
            if token == "^":
                token = _outside_class(pattern[i + 1:end])
            elif token == "\\":
                char = pattern[i + 1]
                token = escapes.get(char) if char.isalnum() else char
            i = end + 1
        elif token == "\\":
            if i == len(pattern):
                return None
            token = pattern[i]
            i += 1
            if token in "AZb":
                continue
            if token.isalnum():
                token = escapes.get(token)
        elif token in "*+?{}":
            return None
        if token is None:
            return None

        repeat = 1
        op = pattern[i:i + 1]
        if op in ("*", "+", "?"):
            repeat = (1 if op == "?" else 3) if longer else int(op == "+")
            i += 1
        elif op == "{":
            end = pattern.find("}", i)
            if end < 0:
                return None
            low, comma, high = pattern[i + 1:end].partition(",")
            if not low.isdecimal() or (high and not high.isdecimal()):
                return None
            repeat = int(low)
            if repeat > 64 or (high and int(high) < repeat):
                return None
            if longer and comma:
                repeat = min(repeat + 2, int(high) if high else 64)
            i = end + 1
        if op in ("*", "+", "?", "{") and pattern.startswith("?", i):
            i += 1
        if len(text) + len(token) * repeat > 64:
            return None
        text += token * repeat
    if stack:
        return None
    return text if longer or first is None else first


def _pattern_value(node, constants):
    if isinstance(node, ast.Constant):
        return scalar(node, constants)
    return constants.get(_simple_ref(node))


def _compiled_patterns(tree, fn, constants):
    compiled = {}
    scopes = [(tree, [""])]
    for cls in tree.body[:512]:
        if isinstance(cls, ast.ClassDef) and fn in cls.body[:512]:
            scopes.append((cls, ["self.", "cls.", cls.name + "."]))
            break
    scopes.append((fn, [""]))
    for scope, prefixes in scopes:
        for stmt in scope.body[:512]:
            if not isinstance(stmt, (ast.Assign, ast.AnnAssign)):
                continue
            call = stmt.value
            if not (isinstance(call, ast.Call) and call.args and _simple_ref(call.func) == "re.compile"):
                continue
            for name in stmt.targets[:8] if isinstance(stmt, ast.Assign) else [stmt.target]:
                if isinstance(name, ast.Name):
                    for prefix in prefixes:
                        compiled[prefix + name.id] = _pattern_value(call.args[0], constants)
    return compiled


def _text_helpers(tree):
    # Infer a possible source, never an output value. Follow local aliases
    # through straight-line transformations. Stop at control flow, nested
    # bindings or an incomplete expression rather than guessing its scope.
    for helper in tree.body[:256]:
        if not isinstance(helper, ast.FunctionDef) or helper.decorator_list:
            continue
        args = helper.args.posonlyargs + helper.args.args
        if len(args) != 1 or None in helper.args.kw_defaults:
            continue
        derived = {args[0].arg}
        budget = 128
        for stmt in helper.body[:32]:
            if isinstance(stmt, ast.Expr) and isinstance(stmt.value, ast.Constant):
                continue
            if isinstance(stmt, ast.Assign) and len(stmt.targets) == 1:
                target = stmt.targets[0]
            elif isinstance(stmt, ast.AnnAssign):
                target = stmt.target
            elif isinstance(stmt, ast.Return):
                target = None
            else:
                break
            if stmt.value is None or (target is not None and not isinstance(target, ast.Name)):
                break
            nodes = list(itertools.islice(ast.walk(stmt.value), budget + 1))
            budget -= len(nodes)
            if budget < 0 or any(isinstance(n, (ast.Lambda, ast.comprehension, ast.NamedExpr,
                                               ast.IfExp, ast.Yield, ast.YieldFrom)) for n in nodes):
                break
            depends = any(isinstance(n, ast.Name) and n.id in derived for n in nodes)
            if target is None:
                if depends:
                    yield helper.name
                break
            if depends:
                derived.add(target.id)
            else:
                derived.discard(target.id)


def _text_paths(tree, fn, params, compiled):
    """Follow simple chains of substitutions back to their input strings."""
    sources = {name: name for name in params}
    subjects, origins = {}, {}
    helpers = None
    callbacks = {n.name: n for n in fn.body[:128] if isinstance(n, ast.FunctionDef)}

    def source(node, depth=0):
        if depth >= 6:
            return
        if isinstance(node, ast.Name):
            return sources.get(node.id)
        nonlocal helpers
        if not isinstance(node, ast.Call):
            return
        if (isinstance(node.func, ast.Name) and len(node.args) == 1 and not node.keywords
                and node.func.id not in sources and node.func.id not in callbacks):
            if helpers is None:
                helpers = set(_text_helpers(tree))
            if node.func.id in helpers or node.func.id == "str":
                return source(node.args[0], depth + 1)
        if not isinstance(node.func, ast.Attribute):
            return
        obj, method = node.func.value, node.func.attr
        if method in ("strip", "lstrip", "rstrip", "lower", "upper", "casefold",
                      "title", "capitalize", "swapcase", "replace"):
            return source(obj, depth + 1)
        if method not in ("sub", "subn"):
            return
        module = _simple_ref(obj) == "re"
        if not (module or _simple_ref(obj) in compiled or
                isinstance(obj, ast.Call) and _simple_ref(obj.func) == "re.compile"):
            return
        index = 2 if module else 1
        options = {k.arg: k.value for k in node.keywords[:8]}
        arg = node.args[index] if index < len(node.args) else options.get("string")
        name = source(arg, depth + 1)
        if name:
            origins[node] = name
            choices = subjects.setdefault(name, [])
            # A delimiter or replacement passed into a pattern may itself
            # contain punctuation. Couple it to a subject that exercises it.
            for expr in [*node.args[:index], options.get("pattern"), options.get("repl")]:
                if expr is None:
                    continue
                if isinstance(expr, ast.Name):
                    expr = callbacks.get(expr.id, expr)
                items = list(itertools.islice(ast.walk(expr), 48))
                bound = {n.arg for n in items if isinstance(n, ast.arg)}
                bound.update(n.id for n in items if isinstance(n, ast.Name) and isinstance(n.ctx, ast.Store))
                for item in items:
                    if isinstance(item, ast.Name) and item.id not in bound:
                        option = sources.get(item.id)
                        if option and option != name and option not in choices:
                            choices.append(option)
        if method == "sub":
            return name

    budget = 128

    def visit(block, depth=0):
        nonlocal budget
        for stmt in block:
            if budget <= 0 or depth > 4:
                break
            budget -= 1
            if isinstance(stmt, (ast.Assign, ast.AnnAssign)):
                origin = source(stmt.value)
                for target in stmt.targets[:8] if isinstance(stmt, ast.Assign) else [stmt.target]:
                    if isinstance(target, ast.Name):
                        sources[target.id] = origin
            elif isinstance(stmt, ast.Return):
                source(stmt.value)
            elif isinstance(stmt, ast.If):
                before = sources.copy()
                visit(stmt.body, depth + 1)
                left = sources.copy()
                sources.clear()
                sources.update(before)
                visit(stmt.orelse, depth + 1)
                # After a branch, retain only unambiguous input origins.
                for key in list(sources):
                    if sources[key] != left.get(key):
                        sources.pop(key)
    visit(fn.body)
    return subjects, origins


def text_variants(params, defaults, baseline, subjects):
    """Probe repeated, leading and embedded boundaries in a single short string."""
    positions = {p.arg: i for i, p in enumerate(params)}
    for name, options in subjects.items():
        if name not in positions:
            continue
        pos = positions[name]
        for separator in (" ", "-", "_", ".", "/", "'", ":", "\\", "\n", "’"):
            # Vary casing, digit placement and character width around a
            # separator. Keep the rest of the call at its baseline.
            values = baseline.copy()
            values[pos] = separator.join(("", "aB", "", "CDd", "2e", "Éf", ""))
            yield values
        # Exercise token transitions both inside a word and at its end.
        # Leading/trailing delimiters can mask end-of-string conditions.
        for token in ("aB", "ABc", "a2", "2A", "Éà"):
            values = baseline.copy()
            values[pos] = token + "x " + token + "_" + token
            yield values
        indexes = [positions[key] for key in options if key in positions]
        # Replacement templates can expand escapes even when the
        # delimiter does not occur literally in the original subject.
        for template in (r"\n", r"\g<0>", r"\1"):
            for index in indexes[:2]:
                if not isinstance(baseline[index], str) and (params[index].annotation or defaults[index]):
                    continue
                values = baseline.copy()
                values[pos] = "a-B c_d.1" + template + "e"
                values[index] = template
                yield values
        for separator in (".", "+", "\\", "|", "*", "-", " ", "$", "[]", "ab", "?", "^", "(", ")"):
            for index in indexes[:2]:
                if not isinstance(baseline[index], str) and (params[index].annotation or defaults[index]):
                    continue
                values = baseline.copy()
                values[pos] = separator.join(("a", "", "B", "1", ""))
                values[index] = separator
                yield values


def pattern_examples(tree, fn, constants):
    """Combine simple format guards with literal lengths and affixes."""
    params = {arg.arg for arg in fn.args.posonlyargs + fn.args.args + fn.args.kwonlyargs}
    result, sizes, fills, starts, ends = {}, {}, {}, {}, {}
    characters = {"isdigit": "1", "isdecimal": "1", "isnumeric": "1", "isupper": "A",
                  "islower": "a", "isalpha": "a", "isalnum": "a"}
    constants = constants.copy()
    for stmt in fn.body[:128]:
        if isinstance(stmt, (ast.Assign, ast.AnnAssign)):
            for target in stmt.targets[:8] if isinstance(stmt, ast.Assign) else [stmt.target]:
                if isinstance(target, ast.Name):
                    constants[target.id] = _pattern_value(stmt.value, constants)
    compiled = _compiled_patterns(tree, fn, constants)
    subjects, origins = _text_paths(tree, fn, params, compiled)
    for node in itertools.islice(ast.walk(fn), 1500):
        if isinstance(node, ast.Compare):
            parts = [node.left, *node.comparators[:6]]
            for pos, item in enumerate(parts):
                if not (isinstance(item, ast.Call) and getattr(item.func, "id", "") == "len" and item.args):
                    continue
                name = _string_param(item.args[0])
                if name in params:
                    for other in parts[max(pos - 1, 0):pos] + parts[pos + 1:pos + 2]:
                        size = _pattern_value(other, constants)
                        if type(size) is int and 0 <= size <= 64:
                            sizes.setdefault(name, []).extend((size, size + 1, size - 1))
        if not isinstance(node, ast.Call) or not isinstance(node.func, ast.Attribute):
            continue
        obj, method = node.func.value, node.func.attr
        if method in ("match", "search", "fullmatch", "findall", "finditer", "split", "sub", "subn"):
            # sub and subn take a replacement before the subject. The module
            # API also takes the pattern before the other arguments.
            index = int(method in ("sub", "subn"))
            keywords = {kw.arg: kw.value for kw in node.keywords[:8]}
            if getattr(obj, "id", "") == "re":
                pattern = _pattern_value(node.args[0] if node.args else keywords.get("pattern"), constants)
                index += 1
            elif isinstance(obj, ast.Call) and _simple_ref(obj.func) == "re.compile" and obj.args:
                pattern = _pattern_value(obj.args[0], constants)
            else:
                pattern = compiled.get(_simple_ref(obj))
            subject = node.args[index] if index < len(node.args) else keywords.get("string")
            name = origins.get(node) or _string_param(subject)
            if name in params and isinstance(pattern, str) and pattern:
                choices = result.setdefault(name, [])
                for longer in (False, True):
                    value = _pattern_sample(pattern, longer)
                    if value is None:
                        continue
                    candidates = [value]
                    if method in ("split", "sub", "subn", "findall", "finditer", "search") and value:
                        candidates.append("a" + value + "b" + value)
                    for candidate in candidates:
                        if len(candidate) <= 64 and candidate not in choices and len(choices) < 6:
                            choices.append(candidate)
        name = _string_param(obj.value if isinstance(obj, ast.Subscript) else obj)
        if name not in params:
            continue
        if method in characters and (name not in fills or method not in ("isalpha", "isalnum")):
            fills[name] = characters[method]
        if method in ("startswith", "endswith") and node.args:
            value = _pattern_value(node.args[0], constants)
            if isinstance(value, str):
                (starts if method == "startswith" else ends)[name] = value

    for name, char in fills.items():
        prefix, suffix = starts.get(name, ""), ends.get(name, "")
        fixed = len(prefix) + len(suffix)
        choices = result.setdefault(name, [])
        for length in sizes.get(name, [])[:6] + [fixed + 1, fixed + 4]:
            if fixed < length <= 64 and len(choices) < 6:
                value = prefix + char * (length - fixed) + suffix
                if value not in choices:
                    choices.append(value)
    return {name: choices for name, choices in result.items() if choices}, subjects
