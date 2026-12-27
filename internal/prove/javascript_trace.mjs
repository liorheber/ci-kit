// Only an in-process inspector session on this worker. No listener, source
// rewrites, project-provided conditions, remapping or coverage files.
async function watchEdits(files) {
  let session;
  function stop() {
    try { session?.disconnect(); } catch {}
    session = null;
  }
  const post = (method, args = {}) => new Promise((resolve, reject) => {
    session.post('Debugger.' + method, args, (err, result) => err ? reject(err) : resolve(result));
  });
  const same = (a, b) => a?.scriptId === b.scriptId &&
    a.lineNumber === b.lineNumber && a.columnNumber === b.columnNumber;
  try {
    const {Session} = await import('node:inspector');
    session = new Session();
    session.connect();
    const scripts = new Map();
    function parsed({params}) {
      if (!params.url.startsWith('file:')) return;
      // Ambiguous URLs, custom origins and transformed scripts are not
      // evidence that we ran the file from the snapshot.
      const valid = !scripts.has(params.url) && !params.hasSourceURL &&
        !params.sourceMapURL && !params.isLiveEdit && !params.startLine && !params.startColumn;
      scripts.set(params.url, valid ? params.scriptId : null);
    }
    session.on('Debugger.scriptParsed', parsed);
    await post('enable');
    session.off('Debugger.scriptParsed', parsed);

    const groups = [];
    let bytes = 2 << 20, sites = 0;
    for (const [index, {path:name, ranges}] of files.entries()) {
      if (!ranges?.length || !/\.[cm]?js$/.test(name)) continue;
      const local = path.resolve(here, name);
      if (!local.startsWith(here + path.sep)) continue;
      const scriptId = scripts.get(pathToFileURL(local).href);
      if (!scriptId || fs.realpathSync(local) !== local) continue;
      const stat = fs.statSync(local);
      if (!stat.isFile() || stat.size > 256000) continue;
      if ((bytes -= stat.size) < 0) break;
      const {scriptSource} = await post('getScriptSource', {scriptId});
      if (scriptSource !== fs.readFileSync(local, 'utf8') || /\r(?!\n)|[\u2028\u2029]/.test(scriptSource)) continue;
      const lines = scriptSource.split('\n');
      const {locations} = await post('getPossibleBreakpoints', {
        start:{scriptId, lineNumber:0, columnNumber:0}
      });
      // A block counter can include statements on untaken branches.
      // Require every breakable location on this line in the same call.
      // Short-circuit expressions may share just one site across arms.
      const byLine = new Map();
      let range = 0;
      for (const {lineNumber, columnNumber, type} of locations) {
        const n = lineNumber + 1;
        while (range < ranges.length && n >= ranges[range][1]) range++;
        if (range === ranges.length) break;
        if (n < ranges[range][0] || /\?|&&|\|\|/.test(lines[lineNumber])) continue;
        if (!byLine.has(n)) byLine.set(n, []);
        byLine.get(n).push({location:{scriptId,lineNumber,columnNumber}, type});
      }
      for (const [n, points] of byLine) {
        if (points.every(p => p.type === 'return')) continue;
        if (sites + points.length > 64) break;
        groups.push({hit:[index,n], points});
        sites += points.length;
      }
      if (sites >= 64) break;
    }
    if (!groups.length) return stop();

    const armed = new Map();
    let active, budget = 1024;
    session.on('Debugger.paused', ({params}) => {
      try {
        for (const breakpointId of params.hitBreakpoints ?? []) {
          const point = armed.get(breakpointId);
          if (!point) continue;
          if (active && same(params.callFrames[0]?.location, point.location)) active.add(point);
          // One-shot even inside a hot loop. Re-arm for the next input.
          armed.delete(breakpointId);
          point.armed = false;
          session.post('Debugger.removeBreakpoint', {breakpointId}, err => { if (err) stop(); });
        }
      } finally {
        session?.post('Debugger.resume', {}, () => {});
      }
    });
    return async function prepare() {
      if (!session) return;
      try {
        for (const {points} of groups) for (const point of points) {
          if (point.armed) continue;
          if (--budget < 0) return stop();
          const {breakpointId, actualLocation} = await post('setBreakpoint', {location:point.location});
          // Never accept V8 moving the breakpoint to a nearby statement.
          if (!same(actualLocation, point.location)) return stop();
          armed.set(breakpointId, point);
          point.armed = true;
        }
        const hits = new Set();
        return {
          // Restrict attribution to the synchronous public call. Ignore
          // imports, background jobs, result serialization and setup.
          invoke(fn, owner, args) {
            active = hits;
            try { return Reflect.apply(fn, owner, args); }
            finally { active = undefined; }
          },
          lines() {
            if (!session) return [];
            return groups.filter(g => g.points.every(p => hits.has(p))).map(g => g.hit);
          }
        };
      } catch { stop(); }
    };
  } catch { stop(); } // Inspector unavailable or ambiguous. Keep the call untraced.
}
