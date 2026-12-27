// Walk local declarations without exporting or evaluating private code. The
// lexical approximation only chooses probes. Evidence comes from public APIs.
function changedHelpers(js, edited) {
  const text = mask(js);
  const headers = /(?:^|(?<=[;{}]))[ \t]*(?:export\s+)?(?:async\s+)?(function\s*\*?|const|let|var)\s+([\w$]+)\s*(?=[=(])/gm;
  const helpers = new Map();
  let m;
  while ((m = headers.exec(text)) && helpers.size < 2048) {
    const start = m.index;
    let end = headers.lastIndex;
    const declaration = m[1].startsWith('function');
    for (let depth = 0; end < text.length; end++) {
      const c = text[end];
      if ('({['.includes(c)) depth++;
      if (')}]'.includes(c)) {
        if (--depth < 0) break;
        if (depth === 0 && declaration && c === '}') { end++; break; }
      }
      if (depth === 0 && c === ';') break;
      if (depth === 0 && !declaration && c === '\n' &&
          !/[=+*?:>]\s*$/.test(text.slice(start, end))) break;
    }
    headers.lastIndex = end;
    helpers.set(m[2], { body: js.slice(start, end), clean: text.slice(start, end), changed: edited(start, end) });
  }
  return code => {
    const queue = [mask(code)];
    const seen = new Set();
    const related = [];
    for (const body of queue) {
      for (const m of body.matchAll(/(?<![\w$.])[\w$]+/g)) {
        const name = m[0];
        if (seen.has(name) || !helpers.has(name) || seen.size >= 64) continue;
        seen.add(name);
        const helper = helpers.get(name);
        if (helper.changed) related.push(helper.body);
        queue.push(helper.clean);
      }
    }
    return related.join('\n');
  };
}

function constructorChanged(scope, parent, edited) {
  const clean = mask(scope);
  const ctor = /\bconstructor\s*\(/.exec(clean);
  if (!ctor) return false;
  let depth = 0;
  for (let i = ctor.index; i < clean.length; i++) {
    if ('({['.includes(clean[i])) depth++;
    if (')}]'.includes(clean[i])) {
      depth--;
      if (!depth && clean[i] === '}') return edited(parent + ctor.index, parent + i + 1);
    }
  }
  return false;
}

// Bound functions have no readable Function#toString body. Recover a
// unique declaration when possible. Only the real exported function runs.
function boundExamples(name, entry, js, source, boundary) {
  const fn = entry.fn;
  const original = fn.name.replace(/^(?:bound )+/, '');
  if (!fn.name.startsWith('bound ') || !Number.isInteger(fn.length) ||
      fn.length < 0 || fn.length > 12) return [];
  const parametersForCall = [];
  if (/^[A-Za-z_]\w*$/.test(original)) {
    const pattern = new RegExp(String.raw`\b` + original + String.raw`\s*\(`, 'g');
    const matches = [...mask(js).matchAll(pattern)].slice(0, 2);
    if (matches.length === 1) {
      const offset = matches[0].index;
      const args = parameters(js.slice(offset), source.slice(offset));
      if (fn.length && args.length >= fn.length && !args.some(p => p.includes('=')))
        parametersForCall.push(...args.slice(-fn.length));
    }
  }
  // Keep TypeScript calls type-directed. A native signature by itself
  // supplies no evidence that an arbitrary value satisfies the interface.
  if (typed && parametersForCall.length < fn.length) {
    return [...testCalls(name, false, false)].slice(0, 24).map(args=>({args,source:'test'}));
  }
  while (parametersForCall.length < fn.length) parametersForCall.push('arg' + parametersForCall.length);
  const signature = '(' + parametersForCall.join(',') + ')';
  return inputs(name, signature, signature, entry, boundary, '');
}

function discover() {
  const source = fs.readFileSync(file, 'utf8');
  if (typed) findAliases(source);
  const js = typed ? nodeModule.stripTypeScriptTypes(source) : source;
  const starts = [0];
  for (let i = 0; i < js.length; i++) if (js[i] === '\n') starts.push(i + 1);
  const edited = (start, end) => request.lines?.some(n =>
    starts[n-1] < end && (starts[n] ?? js.length) > start);
  const relatedTo = changedHelpers(js, edited);
  const targets = [];
  for (const [name, entry] of functions) {
    const {fn, owner, instance} = entry;
    const code = Function.prototype.toString.call(fn);
    const scope = instance === undefined ? js : Function.prototype.toString.call(owner);
    const parent = js.indexOf(scope);
    const inner = scope.indexOf(code);
    if (parent < 0 || inner < 0) continue; // re-export or generated function
    const offset = parent + inner;
    const related = relatedTo(code);
    if (!related && !edited(offset, offset + code.length) &&
        !(instance && constructorChanged(scope, parent, edited))) continue;
    const original = source.slice(offset, offset + code.length);
    targets.push({ name, inputs: inputs(name, code, original, entry, related + '\n' + (request.boundary ?? ''), source.slice(parent, parent + scope.length)) });
  }
  if (!targets.length && request.boundary === undefined && functions.size <= 8) {
    // A factory can close over an edited value without naming it in the
    // returned function. Probe the actual small public surface, but flag
    // the missing link so an equal result cannot certify a clean change.
    const lines = js.split('\n');
    const boundary = (request.lines ?? []).map(n => lines[n - 1] || '').join('\n').slice(0, 4096);
    if (!mask(boundary).trim()) return targets;
    for (const [name, entry] of functions) {
      const code = Function.prototype.toString.call(entry.fn);
      if (code.includes('[native code]')) {
        const examples = boundExamples(name, entry, js, source, boundary);
        if (examples.length) targets.push({name, indirect:true, inputs:examples});
        continue;
      }
      if (code.length > 65536) continue;
      const scope = entry.instance === undefined ? js : Function.prototype.toString.call(entry.owner);
      const parent = js.indexOf(scope);
      const inner = scope.indexOf(code);
      if (typed && (parent < 0 || inner < 0)) continue;
      const original = parent >= 0 && inner >= 0 ? source.slice(parent+inner,parent+inner+code.length) : code;
      const examples = inputs(name, code, original, entry, boundary, parent >= 0 ? source.slice(parent, parent+scope.length) : scope);
      if (examples.length) targets.push({name, indirect:true, inputs:examples.slice(0,48)});
    }
  }
  return targets;
}

// A module containing only configuration often has no callable exports.
// Resolve direct imports from siblings, then ask a fresh process to discover
// exports at the lines that actually use a changed binding.
function callers() {
  const lines = fs.readFileSync(file, 'utf8').split('\n');
  const boundary = (request.lines ?? []).map(n => lines[n-1]).join('\n').slice(0, 4096);
  const names = new Set();
  for (const m of mask(boundary).matchAll(/\b(?:const\s+|let\s+|var\s+|exports\.)([\w$]+)\s*[:=]/g)) names.add(m[1]);
  const whole = /\bmodule\.exports\s*=|\bexport\s+default\b/.test(mask(boundary));
  if (!names.size && !whole) return [];
  const dir = path.dirname(file);
  const results = [];
  let budget = 4 << 20;
  for (const folder of dir === here ? [dir] : [dir, path.dirname(dir)]) {
    for (const entry of fs.readdirSync(folder, { withFileTypes: true })) {
      const p = path.join(folder, entry.name);
      if (p === file || !entry.isFile() || !/\.[cm]?[jt]s$/.test(p) ||
          /(?:^|\.)(?:test|spec|d)\.|^test_/.test(entry.name)) continue;
      const size = fs.statSync(p).size;
      if (size > 256_000) continue;
      if ((budget -= size) < 0 || results.length >= 4) return results;
      const source = fs.readFileSync(p, 'utf8');
      const code = mask(source);
      const bindings = new Set();
      const importOffsets = [];
      for (const m of source.matchAll(imports)) {
        if (source[m.index] !== code[m.index] || !m[4].startsWith('.')) continue;
        const resolved = path.resolve(folder, m[4]);
        if (resolved !== file && resolved !== file.slice(0, -path.extname(file).length) &&
            resolved.replace(/\.([cm]?)js$/, '.$1ts') !== file) continue;
        importOffsets.push([m.index, m.index + m[0].length]);
        const binding = m[1] || m[2];
        if (binding.startsWith('{')) {
          for (const part of binding.slice(1, -1).split(',')) {
            const [key, alias] = part.trim().split(/\s+as\s+|\s*:\s*/);
            if (whole || names.has(key)) bindings.add(alias || key);
          }
        } else {
          const local = binding.split(/\s+as\s+/).at(-1);
          if (whole) bindings.add(local);
          for (const key of names) bindings.add(local + '.' + key);
        }
      }
      if (!bindings.size) continue;
      const uses = [];
      let start = 0;
      code.split('\n').forEach((line, i) => {
        for (const m of line.matchAll(/(?<![\w$.])[\w$]+(?:\.[\w$]+)?/g)) {
          if (!bindings.has(m[0]) && !bindings.has(m[0].split('.')[0])) continue;
          const offset = start + m.index;
          if (importOffsets.some(([a,b]) => a <= offset && offset < b)) continue;
          uses.push(i+1);
          break;
        }
        start += line.length + 1;
      });
      if (uses.length) results.push({path: path.relative(here, p).split(path.sep).join('/'), lines: uses, boundary});
    }
  }
  return results;
}

if (request.name === undefined) {
  const targets = discover();
  const result = {targets, callers: request.boundary === undefined && targets.every(t=>t.indirect) ? callers() : []};
  writeProtocol(JSON.stringify(result));
  process.exit(0);
} else {
  const batch = request.inputs;
  const session = batch.some(input => input.step) ? new Map() : null;
  // Listening keeps the worker live even for promises with no active handles.
  port.on('message', async index => {
    const input = batch[index];
    const target = functions.get(input.step || request.name);
    if (!target) throw Error('export unavailable');
    port.postMessage(await observe(target, input, session));
  });
  port.postMessage(null);
}
