# Embedded Python adapter. Trace only evaluation on the calling thread.
# Discovery and the initial module import must not inflate line coverage.
from bisect import bisect_right


class ChangedLineTrace:
    def __init__(self, files):
        self.files = {}
        # Bound metadata even when a batch exercises a large diff repeatedly.
        self.remaining = 65536
        if not files:
            return
        root = Path.cwd()
        for index, file in enumerate(files):
            if file["ranges"]:
                path = str(root / file["path"])
                boundaries = [n for pair in file["ranges"] for n in pair]
                self.files[path] = self._watch(index, boundaries)

    def _watch(self, index, boundaries):
        # Git emits disjoint intervals in document order. Inside an interval
        # an odd number of its start/end boundaries precedes the current line.
        def watch(frame, event, arg):
            if event == "line" and self.remaining:
                line = frame.f_lineno
                if line is not None and bisect_right(boundaries, line) % 2:
                    key = index, line
                    if key not in self.hits:
                        self.hits.add(key)
                        self.remaining -= 1
            return watch
        return watch

    def _dispatch(self, frame, event, arg):
        return self.files.get(frame.f_code.co_filename)

    def run(self, evaluate, *args):
        if not self.files or not self.remaining or sys.gettrace() is not None:
            return evaluate(*args)
        self.hits = set()
        sys.settrace(self._dispatch)
        try:
            result = evaluate(*args)
        finally:
            sys.settrace(None)
        if self.hits:
            result["lines"] = sorted(self.hits)
        return result
