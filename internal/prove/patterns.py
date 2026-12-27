# Embedded with python.py and branches.py. Discovery never compiles or
# evaluates a project regex. Only actual replay can confirm a candidate.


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
            if pattern.startswith("?:", i):
                i += 2
            elif pattern.startswith("?P<", i):
                end = pattern.find(">", i)
                if end < 0:
                    return None
                i = end + 1
            stack.append((text, first))
            text, first = "", None
            continue
        if token == ")":
            if not stack:
                return None
            token = text if longer or first is None else first
            text, first = stack.pop()
        elif token == ".":
            token = "a"
        elif token == "[":
            end = pattern.find("]", i)
            if end <= i or pattern[i] == "^" or pattern[end - 1] == "\\":
                return None
            token = pattern[i]
            if token == "\\":
                token = escapes.get(pattern[i + 1])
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
        if len(text) + len(token) * repeat > 64:
            return None
        text += token * repeat
    if stack:
        return None
    return text if longer or first is None else first


def _pattern_ref(node):
    if isinstance(node, ast.Name):
        return node.id
    if isinstance(node, ast.Attribute) and isinstance(node.value, ast.Name):
        return node.value.id + "." + node.attr


def _pattern_value(node, constants):
    if isinstance(node, ast.Constant):
        return scalar(node, constants)
    return constants.get(_pattern_ref(node))


def _compiled_patterns(tree, fn, constants):
    compiled = {}
    scopes = [(tree, [""])]
    for cls in tree.body[:512]:
        if isinstance(cls, ast.ClassDef) and fn in cls.body[:512]:
            scopes.append((cls, ["self.", "cls.", cls.name + "."]))
            break
    for scope, prefixes in scopes:
        for stmt in scope.body[:512]:
            if not isinstance(stmt, (ast.Assign, ast.AnnAssign)):
                continue
            call = stmt.value
            if not (isinstance(call, ast.Call) and call.args and _pattern_ref(call.func) == "re.compile"):
                continue
            for name in stmt.targets[:8] if isinstance(stmt, ast.Assign) else [stmt.target]:
                if isinstance(name, ast.Name):
                    for prefix in prefixes:
                        compiled[prefix + name.id] = _pattern_value(call.args[0], constants)
    return compiled


def pattern_examples(tree, fn, constants):
    """Combine simple format guards with literal lengths and affixes."""
    params = {arg.arg for arg in fn.args.posonlyargs + fn.args.args + fn.args.kwonlyargs}
    result, sizes, fills, starts, ends = {}, {}, {}, {}, {}
    characters = {"isdigit": "1", "isdecimal": "1", "isnumeric": "1", "isupper": "A",
                  "islower": "a", "isalpha": "a", "isalnum": "a"}
    compiled = None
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
        if method in ("match", "search", "fullmatch") and node.args:
            if getattr(obj, "id", "") == "re" and len(node.args) >= 2:
                pattern, subject = _pattern_value(node.args[0], constants), node.args[1]
            else:
                if compiled is None:
                    compiled = _compiled_patterns(tree, fn, constants)
                pattern, subject = compiled.get(_pattern_ref(obj)), node.args[0]
            name = _string_param(subject)
            if name in params and pattern:
                choices = result.setdefault(name, [])
                for longer in (False, True):
                    value = _pattern_sample(pattern, longer)
                    if value is not None and value not in choices and len(choices) < 6:
                        choices.append(value)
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
    return {name: choices for name, choices in result.items() if choices}
