// Find the end of a declaration in masked source. For methods and functions
// stop after the body, even when another declaration follows on the same line.
function declarationEnd(text, start, end, block) {
  for (let depth = 0; end < text.length; end++) {
    const c = text[end];
    if ('({['.includes(c)) depth++;
    if (')}]'.includes(c)) {
      if (--depth < 0) break;
      if (!depth && block && c === '}') return end + 1;
    }
    if (!depth && c === ';') break;
    if (!depth && !block && c === '\n' &&
        !/[=+*?:>]\s*$/.test(text.slice(start, end))) break;
  }
  return end;
}

// Walk local declarations without exporting or evaluating private code. The
// lexical approximation only chooses probes. Evidence comes from public APIs.
function changedHelpers(js, edited, nested = false) {
  const text = mask(js);
  const headers = /(?:^|(?<=[;{}]))[ \t]*(?:export\s+(?:default\s+)?)?(?:async\s+)?(function\s*\*?|const|let|var)\s+([\w$]+)\s*(?=[=(])/gm;
  const helpers = new Map();
  let budget = 2 << 20;
  let m;
  while ((m = headers.exec(text)) && helpers.size < 2048) {
    const start = m.index;
    const declaration = m[1].startsWith('function');
    const end = declarationEnd(text, start, headers.lastIndex, declaration);
    if (!nested) headers.lastIndex = end;
    else if ((budget -= end-start) < 0) break;
    helpers.set(m[2], { start, body: js.slice(start, end), clean: text.slice(start, end),
      changed: edited(start, end), ambiguous: helpers.has(m[2]) });
  }
  // CommonJS wrappers often delegate to a local object populated after
  // its declaration. Index qualified assignments separately so a method
  // with the same name on a different object is never the only link.
  const assignments = /(?:^|(?<=[;{}]))[ \t]*([\w$]+\.[\w$]+)\s*=\s*(?=(?:async\s+)?(?:function\b|(?:[\w$]+|\([^()]{0,256}\))\s*=>))/gm;
  while ((m = assignments.exec(text)) && helpers.size < 2048) {
    if (m[1].startsWith('this.')) continue;
    const start = assignments.lastIndex;
    const end = declarationEnd(text, start, start, false);
    if (!nested) assignments.lastIndex = end;
    else if ((budget -= end-start) < 0) break;
    helpers.set(m[1], { start, body: js.slice(start, end), clean: text.slice(start, end),
      changed: edited(m.index, end), ambiguous: helpers.has(m[1]) });
  }
  function relatedTo(code) {
    const queue = [mask(code)];
    const seen = new Set();
    const related = [];
    for (const body of queue) {
      // A simple formal hides a same-named module binding. Avoid treating
      // a class method's own name as a reference to a free function.
      const signature = body.trimStart().replace(/^(?:export\s+)?(?:const|let|var)\s+[\w$]+\s*=\s*/, '');
      const method = /^(?:static\s+)?(?:async\s+)?\*?\s*#?[\w$]+\s*\([^()]*\)\s*\{/.test(signature);
      const callable = method || /^(?:export\s+(?:default\s+)?)?(?:async\s+)?(?:function\b|(?:[\w$]+|\([^()]*\))\s*=>)/.test(signature);
      const formals = new Set(callable ? parameters(signature, signature).filter(p => /^[\w$]+$/.test(p)) : []);
      function follow(name) {
        if (seen.has(name) || !helpers.has(name) || seen.size >= 64) return;
        seen.add(name);
        const helper = helpers.get(name);
        if (helper.ambiguous && name.includes('.')) return;
        if (helper.changed) related.push(helper.body);
        queue.push(helper.clean);
      }
      for (const m of body.matchAll(/(?<![\w$.#])([\w$]+)(?:\.([\w$]+))?/g)) {
        if (formals.has(m[1]) || method && m.index < body.indexOf('(')) continue;
        follow(m[1]);
        if (m[2]) follow(m[0]);
      }
    }
    return related.join('\n');
  }
  return { relatedTo, helpers };
}

// Private members do not appear in Object.getOwnPropertyNames. Follow
// explicit receiver references inside this class only. Separate instance
// and static members, including same-named methods on different classes.
function classHelpers(scope, parent, edited, relatedTo) {
  const clean = mask(scope);
  const name = /^class\s+([\w$]+)/.exec(clean)?.[1];
  const statics = new Map(), instances = new Map();
  const header = /(?:^|(?<=[;{}]))[ \t]*(?:(static)\s+)?(?:(?:async|get|set)\s+)?\*?\s*(#?[\w$]+)\s*(?=[(=])/gm;
  let m;
  while ((m = header.exec(clean)) && statics.size + instances.size < 512) {
    const start = m.index;
    const end = declarationEnd(clean, start, header.lastIndex, clean[header.lastIndex] === '(');
    header.lastIndex = end;
    const instance = !m[1];
    const members = instance ? instances : statics;
    members.set(m[2], {
      instance, body: scope.slice(start, end), changed: edited(parent + start, parent + end)
    });
  }
  return (code, instance) => {
    const queue = new Set([{body:code, instance}]);
    const ctor = instances.get('constructor');
    if (instance && ctor) queue.add(ctor);
    const related = new Set();
    for (const member of queue) {
      if (member.changed) related.add(member.body);
      const helpers = relatedTo(member.body);
      if (helpers) related.add(helpers);
      for (const [, receiver, property] of mask(member.body).matchAll(/(?<![\w$.])([\w$]+)\s*\??\.\s*(#?[\w$]+)/g)) {
        if (receiver !== 'this' && receiver !== name) continue;
        const members = member.instance && receiver === 'this' ? instances : statics;
        const next = members.get(property);
        if (next && queue.size < 64) queue.add(next);
      }
    }
    return [...related].join('\n');
  };
}

// Follow this.method() calls on pre-class prototypes. Restrict edges
// to data methods already collected on this constructor's own prototype.
function prototypeHelpers(owner, js, edited, relatedTo) {
  const members = new Map();
  for (const [name, entry] of functions) {
    if (!(entry.prototypeMethod || entry.singleton) || entry.owner !== owner) continue;
    const body = Function.prototype.toString.call(entry.fn);
    const pos = js.indexOf(body);
    if (pos >= 0 && js.lastIndexOf(body) === pos)
      members.set(name.split('.').at(-1), {body, changed:edited(pos, pos + body.length)});
  }
  return code => {
    const related = new Set(), queue = new Set([{body:code}]);
    for (const member of queue) {
      if (member.changed) related.add(member.body);
      const helpers = relatedTo(member.body);
      if (helpers) related.add(helpers);
      for (const [, key] of mask(member.body).matchAll(/(?<![\w$.])this\s*\??\.\s*([\w$]+)\s*\(/g)) {
        if (members.has(key) && queue.size < 64) queue.add(members.get(key));
      }
    }
    return [...related].join('\n');
  };
}

// Bound functions have no readable Function#toString body. Recover a
// unique declaration when possible. Only the real exported function runs.
function boundExamples(name, entry, js, source, boundary, declaration) {
  const fn = entry.fn;
  const original = fn.name.replace(/^(?:bound )+/, '');
  if (!fn.name.startsWith('bound ') || !Number.isInteger(fn.length) ||
      fn.length < 0 || fn.length > 12) return [];
  const parametersForCall = [];
  let offset;
  if (declaration && /^(?:export\s+)?(?:const|let|var)\s+[\w$]+\s*=\s*(?:async\s+)?\([^()]*\)\s*=>/.test(declaration.clean.trimStart())) {
    offset = declaration.start + declaration.clean.indexOf('(');
  } else if (/^[A-Za-z_]\w*$/.test(original)) {
    const pattern = new RegExp(String.raw`\b` + original + String.raw`\s*\(`, 'g');
    const matches = [...mask(js).matchAll(pattern)].slice(0, 2);
    if (matches.length === 1) offset = matches[0].index;
  }
  if (offset !== undefined) {
    const args = parameters(js.slice(offset), source.slice(offset));
    if (fn.length && args.length >= fn.length && !args.some(p => p.includes('=')))
      parametersForCall.push(...args.slice(-fn.length));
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

// An edit to an export list can change the selected implementation without
// editing any function body. Match only explicit names. Runtime lookup and
// replay still use the public module, never the private declaration.
function editedExports(js, edited) {
  const names = new Map();
  const clean = mask(js);
  for (const m of clean.matchAll(/\bexport\s*\{([^}]{1,4096})\}(?:\s*from\s*\?)?/g)) {
    const from = m[0].endsWith('?');
    const specifier = from && /^(["'])(\.{1,2}\/[^'"\\?#\n]+)\1/.exec(js.slice(m.index + m[0].length - 1))?.[2];
    if (from && !specifier) continue;
    const list = m.index + m[0].indexOf('{') + 1;
    const all = edited(m.index, list) || edited(list + m[1].length, m.index + m[0].length);
    for (const item of m[1].matchAll(/[^,]+/g)) {
      const part = item[0].trim();
      const binding = /^([\w$]+)(?:\s+as\s+([\w$]+))?$/.exec(part);
      if (!binding) continue;
      const start = list + item.index + item[0].indexOf(part);
      if (all || edited(start, start + part.length)) names.set(binding[2] || binding[1], specifier || '');
    }
  }
  // Simple local aliases. A call, property lookup or replacement via a
  // factory needs more evidence than the name of an exported function.
  const local = /(?:^|(?<=[;}]))[ \t]*(?:export\s+default\s+|(?:module\.exports|(?:module\.)?exports\.([\w$]+))\s*=\s*)[\w$]+[ \t]*(?=;|$)/gm;
  for (const m of clean.matchAll(local)) {
    if (edited(m.index, m.index + m[0].length)) names.set(m[1] || 'default', '');
  }
  return names;
}

// A TypeScript barrel has no signature of its own. Recover the annotation
// only when the exported function's complete stripped source occurs exactly
// once in a local sibling. Keep the sibling's aliases scoped to that file.
const exportSources = new Map();
function reExportSource(specifier) {
  if (exportSources.has(specifier)) return exportSources.get(specifier);
  if (exportSources.size >= 16) return;
  exportSources.set(specifier, undefined);
  const filePath = path.resolve(path.dirname(file), specifier);
  if (!filePath.startsWith(here + path.sep)) return;
  const sibling = /\.[cm]?js$/.test(filePath) ? filePath.replace(/js$/, 'ts') : filePath;
  if (!/\.[cm]?ts$/.test(sibling) || sibling !== filePath && fs.existsSync(filePath)) return;
  try {
    const stat = fs.lstatSync(sibling);
    if (!stat.isFile() || stat.size > 256_000 || !fs.realpathSync(sibling).startsWith(here + path.sep)) return;
    const source = fs.readFileSync(sibling, 'utf8');
    const result = {source, sibling, js:nodeModule.stripTypeScriptTypes(source)};
    exportSources.set(specifier, result);
    return result;
  } catch { /* Without the local signature only literal test calls are usable. */ }
}

function reExportExamples(name, entry, specifier, code) {
  if (!typed) return inputs(name, code, code, entry, '', '');
  const target = reExportSource(specifier);
  const start = target?.js.indexOf(code) ?? -1;
  if (start < 0 || start !== target.js.lastIndexOf(code)) {
    return [...testCalls(name, false, false)].slice(0, 32).map(args => ({args, source:'test'}));
  }
  const previous = new Map(aliases);
  try {
    aliases.clear();
    if (!target.aliases) {
      findAliases(target.source, target.sibling);
      target.aliases = new Map(aliases);
    } else {
      for (const [name, type] of target.aliases) aliases.set(name, type);
    }
    return inputs(name, code, target.source.slice(start, start + code.length), entry, '', '');
  } finally {
    aliases.clear();
    for (const [name, type] of previous) aliases.set(name, type);
  }
}

function discover() {
  if (transformedTarget) {
    findAliases(transformedTarget.source);
    return transformedMethods(transformedTarget);
  }
  const source = fs.readFileSync(file, 'utf8');
  if (typed) findAliases(source);
  const js = typed ? nodeModule.stripTypeScriptTypes(source) : source;
  const starts = [0];
  for (let i = 0; i < js.length; i++) if (js[i] === '\n') starts.push(i + 1);
  const edited = (start, end) => request.lines?.some(n =>
    starts[n-1] < end && (starts[n] ?? js.length) > start);
  const {relatedTo, helpers} = changedHelpers(js, edited);
  const bindings = editedExports(js, edited);
  const classes = new Map();
  const targets = [];
  for (const [name, entry] of functions) {
    const {fn, owner, instance} = entry;
    const code = Function.prototype.toString.call(fn);
    if (instance === undefined && bindings.get(name) && !code.includes('[native code]')) {
      targets.push({name, inputs:reExportExamples(name, entry, bindings.get(name), code)});
      continue;
    }
    if (entry.singleton) {
      const ctor = entry.ctor && Function.prototype.toString.call(entry.ctor);
      const klass = ctor && /^class\b/.test(ctor);
      const scope = klass ? ctor : js;
      const start = js.indexOf(scope), inner = scope.indexOf(code);
      if (start < 0 || inner < 0 || scope.lastIndexOf(code) !== inner || js.lastIndexOf(scope) !== start) continue;
      const offset = start + inner;
      if (!classes.has(owner)) classes.set(owner, klass
        ? classHelpers(scope, start, edited, relatedTo)
        : prototypeHelpers(owner, js, edited, relatedTo));
      let related = classes.get(owner)(code, true);
      if (ctor && !klass) {
        const pos = js.indexOf(ctor);
        if (pos >= 0 && js.lastIndexOf(ctor) === pos && edited(pos, pos + ctor.length)) related += '\n' + ctor;
      }
      if (related || edited(offset, offset + code.length))
        targets.push({name, inputs:inputs(name, code, source.slice(offset, offset + code.length),entry,related,scope)});
      continue;
    }
    if (entry.prototypeMethod) {
      const ctor = Function.prototype.toString.call(owner);
      const decl = js.indexOf(ctor), offset = js.indexOf(code);
      if (decl < 0 || offset < 0 || offset !== js.lastIndexOf(code)) continue;
      if (!classes.has(owner)) classes.set(owner, prototypeHelpers(owner, js, edited, relatedTo));
      const related = classes.get(owner)(code);
      if (!related && !edited(offset, offset + code.length) && !edited(decl, decl + ctor.length)) continue;
      targets.push({name, inputs: inputs(name, code, source.slice(offset, offset + code.length),
        entry, related, source.slice(decl, decl + ctor.length))});
      continue;
    }
    if (code.includes('[native code]') && typeof fn.name === 'string' && fn.name.startsWith('bound ')) {
      const declaration = helpers.get(fn.name.replace(/^(?:bound )+/, ''));
      if (declaration && !declaration.ambiguous) {
        const related = relatedTo(declaration.body);
        if (declaration.changed || related) {
          const boundary = [declaration.body, related, request.boundary].join('\n');
          const examples = boundExamples(name, entry, js, source, boundary, declaration);
          // A bound name is a hint, not an identity check. Keep the target
          // even when no supported TypeScript arguments can be generated.
          targets.push({name, indirect:true, inputs:examples});
        }
      }
      continue;
    }
    const scope = instance === undefined ? js : Function.prototype.toString.call(owner);
    const parent = js.indexOf(scope);
    const inner = scope.indexOf(code);
    if (parent < 0 || inner < 0) continue; // re-export or generated function
    const offset = parent + inner;
    if (instance !== undefined && !classes.has(owner))
      classes.set(owner, classHelpers(scope, parent, edited, relatedTo));
    const related = instance === undefined ? relatedTo(code) : classes.get(owner)(code, instance);
    if (!related && !bindings.has(name) && !edited(offset, offset + code.length)) continue;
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
      if (entry.prototypeMethod || entry.singleton) continue;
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

// A scalar-only factory descriptor cannot install another callback.
// observe() verifies the real receiver and method before entering the
// traced call. Factory setup itself never contributes hits.
function traceableInput(input) {
  if (input.then?.length) return false;
  if (!input.typed) return true;
  const [descriptor, ...args] = input.args ?? [];
  const init = descriptor?.$factory;
  const scalar = v => v === null || ['boolean','number','string'].includes(typeof v);
  return Array.isArray(init) && init.length <= 12 && init.every(scalar) &&
    args.length <= 12 && args.every(scalar);
}

if (request.name === undefined) {
  const targets = request.route ? linkedTargets(request.route) : discover();
  const search = !request.route && request.boundary === undefined && targets.every(t=>t.indirect);
  const result = {targets, callers:search ? callers() : []};
  if (search && request.explore && !typed) {
    try {
      if (!targets.length) targets.push(...linkedTargets([request.path]));
      if (!result.callers.length) result.routes = publicRoutes();
    } catch { /* Optional package hints must not hide ordinary targets. */ }
  }
  writeProtocol(JSON.stringify(result));
  process.exit(0);
} else {
  const batch = request.inputs;
  const session = batch.some(input => input.step) ? new Map() : null;
  const prepare = request.trace && !typed && !session ? await watchEdits(request.trace) : null;
  // Listening keeps the worker live even for promises with no active handles.
  port.on('message', async index => {
    const input = batch[index];
    const target = functions.get(input.step || request.name);
    if (!target) throw Error('export unavailable');
    const trace = prepare && traceableInput(input) ? await prepare() : null;
    const result = await observe(target, input, session, trace);
    if (trace && result.kind === 'return') result.lines = trace.lines();
    port.postMessage(result);
  });
  port.postMessage(null);
}

// TypeScript parameter properties move code when transformed. Use the
// runtime's source map for edit locations and original parameter types.
function transformedMethods({source, js}) {
  const marker = '\n//# sourceMappingURL=data:application/json;base64,';
  const start = js.lastIndexOf(marker);
  if (start < 0) return [];
  const payload = JSON.parse(Buffer.from(js.slice(start + marker.length).trim(), 'base64').toString());
  const map = new nodeModule.SourceMap(payload);
  js = js.slice(0, start);
  const lines = js.split('\n'), original = source.split('\n');
  const starts = [0], offsets = [0], changed = new Set(request.lines ?? []);
  const hits = [];
  for (const text of original) offsets.push(offsets.at(-1) + text.length + 1);
  for (const [i, text] of lines.entries()) {
    const col = text.search(/\S/);
    if (col >= 0 && changed.has(map.findEntry(i, col).originalLine + 1))
      hits.push(starts[i] + col);
    starts.push(starts[i] + text.length + 1);
  }
  const edited = (a,b) => hits.some(pos => a <= pos && pos < b);
  const {relatedTo} = changedHelpers(js, edited);
  function signature(pos, code) {
    const line = starts.findIndex(n => n > pos) - 1;
    if (line < 0) return;
    const point = map.findEntry(line, pos - starts[line]);
    if (point.generatedLine !== line || !Number.isInteger(point.originalLine)) return;
    const index = offsets[point.originalLine] + point.originalColumn;
    const match = /^[^()]{0,128}\(([^()]{0,2048})\)/.exec(source.slice(index, index + 2200));
    if (!match) return;
    const args = match[1].trim() ? splitType(match[1], ',').filter(Boolean)
      .map(p => p.replace(/^(?:(?:public|protected|private|readonly|override)\s+)+/, '')) : [];
    const actual = parameters(code, code);
    if (actual.length !== args.length || args.some((p,i) =>
      !/^[\w$]+\s*(?:\??\s*:|=)/.test(p) || /^[\w$]+/.exec(p)[0] !== /^[\w$]+/.exec(actual[i])?.[0])) return;
    return args;
  }
  const targets = [];
  for (const [name, entry] of functions) {
    if (entry.prototypeMethod) continue;
    const bound = entry.singleton && typeof entry.ctor === 'function' &&
      /^class\b/.test(Function.prototype.toString.call(entry.ctor));
    const code = Function.prototype.toString.call(entry.fn);
    if (entry.instance === undefined && !bound) {
      const pos = js.indexOf(code);
      if (pos < 0 || js.lastIndexOf(code) !== pos) continue;
      const related = relatedTo(code);
      if (!related && !edited(pos, pos + code.length)) continue;
      const params = signature(pos, code);
      const examples = params
        ? inputs(name, code, code, {...entry, hints:{params}}, related, '')
        : [...testCalls(name, false, false)].slice(0,32).map(args => ({args, source:'test'}));
      targets.push({name, inputs:examples});
      continue;
    }
    const scope = Function.prototype.toString.call(bound ? entry.ctor : entry.owner);
    const parent = js.indexOf(scope), inner = scope.indexOf(code);
    if (parent < 0 || inner < 0 || js.lastIndexOf(scope) !== parent) continue;
    const pos = parent + inner;
    const related = classHelpers(scope, parent, edited, relatedTo)(code, bound || entry.instance);
    if (!related && !edited(pos, pos + code.length)) continue;
    const params = signature(pos, code);
    const ctor = mask(scope).search(/\bconstructor\s*\(/);
    const constructorParams = entry.construct && ctor >= 0
      ? signature(parent + ctor, scope.slice(ctor)) : [];
    const examples = params && constructorParams && constructorParams.length >= (entry.construct ? entry.owner.length : 0)
      ? inputs(name, code, code, {...entry, hints:{params, constructorParams}}, related, scope)
      : [...testCalls(name, entry.instance, entry.construct)].slice(0,32).map(args => ({args, source:'test'}));
    targets.push({name, inputs:examples});
  }
  return targets;
}
