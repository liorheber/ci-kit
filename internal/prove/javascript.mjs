import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import * as nodeModule from 'node:module';
import { workerData } from 'node:worker_threads';

const request = workerData?.request ?? JSON.parse(fs.readFileSync(0, 'utf8'));
const port = workerData?.port;
if (workerData) {
  delete workerData.request;
  delete workerData.port;
}
const file = fs.realpathSync(request.path);
const typed = /\.[cm]?ts$/i.test(file);
const here = process.cwd();
const relative = path.relative(here, file);
if (relative.startsWith('..' + path.sep) || path.isAbsolute(relative)) throw Error('invalid module path');

// Keep module logging out of the JSON response, including import-time output.
process.stdout.write = process.stderr.write.bind(process.stderr);

// Use the async ESM loader API for Node 20.6+ as well as newer releases.
// The loader receives only this embedded code, never a project-chosen script.
// Resolve relative names only after native resolution has failed. Never
// guess between ambiguous files or synthesize missing packages.
if (request.resolveJS) {
  if (typeof nodeModule.register !== 'function')
    throw new SyntaxError('--resolve-js requires Node with module.register');
  async function resolve(specifier, context, next) {
    try { return await next(specifier, context); }
    catch (err) {
      if (!['ERR_MODULE_NOT_FOUND', 'ERR_UNSUPPORTED_DIR_IMPORT'].includes(err.code) ||
          !context.parentURL?.startsWith('file:') || !/^\.{1,2}\//.test(specifier) ||
          /[?#\\]/.test(specifier)) throw err;
      const base = fileURLToPath(new URL(specifier, context.parentURL));
      const root = process.cwd() + path.sep;
      if (path.extname(base) || !base.startsWith(root) ||
          !fileURLToPath(context.parentURL).startsWith(root)) throw err;
      const candidates = [base + '.js', base + '.mjs', path.join(base, 'index.js')];
      const matches = candidates.filter(p => fs.statSync(p, { throwIfNoEntry: false })?.isFile());
      if (matches.length !== 1) throw err;
      const resolved = fs.realpathSync(matches[0]);
      if (!resolved.startsWith(root)) throw err;
      return next(pathToFileURL(resolved).href, context);
    }
  }
  const loader = `import fs from 'node:fs';
    import path from 'node:path';
    import { fileURLToPath, pathToFileURL } from 'node:url';
    export ${Function.prototype.toString.call(resolve)}`;
  nodeModule.register('data:text/javascript;base64,' + Buffer.from(loader).toString('base64'));
}

// TypeScript often targets a build directory, referring to local siblings
// by their emitted extension. Prefer Node's resolution, then look for a real
// source file inside this snapshot. Never synthesize missing dependencies.
if (typed && nodeModule.registerHooks) {
  nodeModule.registerHooks({
    resolve(specifier, context, next) {
      try { return next(specifier, context); }
      catch (err) {
        if (!['ERR_MODULE_NOT_FOUND', 'ERR_UNSUPPORTED_DIR_IMPORT', 'MODULE_NOT_FOUND'].includes(err.code) ||
            !context.parentURL?.startsWith('file:') || !/^\.{1,2}\//.test(specifier) ||
            !/\.[cm]?ts$/.test(context.parentURL)) throw err;
        const base = fileURLToPath(new URL(specifier, context.parentURL));
        if (!base.startsWith(here + path.sep)) throw err;
        const candidates = /\.[cm]?js$/.test(base)
          ? [base.replace(/js$/, 'ts')]
          : [base + '.ts', path.join(base, 'index.ts')];
        for (const sibling of candidates) {
          if (fs.statSync(sibling, { throwIfNoEntry: false })?.isFile())
            return next(pathToFileURL(sibling).href, context);
        }
        throw err;
      }
    }
  });
}
const namespace = await import(pathToFileURL(file).href);
const functions = new Map();
let inspected = 0;
function collect(owner, key, name = key, ancestors = []) {
  if (++inspected > 4096) return;
  const fn = Object.getOwnPropertyDescriptor(owner, key)?.value;
  if (!fn || key === 'module.exports' || ancestors.includes(fn)) return;
  if (typeof fn !== 'function' || !/^class\b/.test(Function.prototype.toString.call(fn))) {
    if (typeof fn === 'function') functions.set(name, { fn, owner });
    // Libraries can attach utilities to their primary callable, or group
    // functions into nested namespaces. Do not invoke getters to find them.
    if (ancestors.length < 3 && (typeof fn === 'function' ||
        (typeof fn === 'object' && [Object.prototype, null].includes(Object.getPrototypeOf(fn))))) {
      for (const member of Object.keys(fn).slice(0, 256)) {
        if (!/^[\w$]+$/.test(member)) continue;
        const prefix = name === 'default' ? '' : name + '.';
        collect(fn, member, prefix + member, [...ancestors, fn]);
      }
    }
    return;
  }
  for (const receiver of [fn, fn.prototype]) {
    for (const key of Object.getOwnPropertyNames(receiver)) {
      if (key === 'constructor' || !/^[\w$]+$/.test(key)) continue;
      const method = Object.getOwnPropertyDescriptor(receiver, key).value;
      if (typeof method !== 'function') continue;
      const instance = receiver !== fn;
      const staticMethod = Object.getOwnPropertyDescriptor(fn, key)?.value;
      const construct = instance && (fn.length > 0 || typeof staticMethod === 'function');
      const prefix = construct ? name + '.prototype' : name;
      functions.set(prefix + '.' + key, { fn: method, owner: fn, instance, construct });
    }
  }
}
for (const name of Object.keys(namespace)) if (name !== 'default') collect(namespace, name);
// CommonJS named bindings are snapshots. Use the actual exports object as
// the receiver when possible, including non-exported properties on "this".
collect(namespace, 'default');

// Only typed inputs opt into these two descriptors. No source or method
// names come from the descriptor. A literal escapes its entire subtree.
const callbacks = new WeakSet();
function hydrate(value, methods, owner, key) {
  if (!value || typeof value !== 'object') return value;
  const keys = Object.keys(value);
  if (Object.hasOwn(value, '$literal') || Object.hasOwn(value, '$callback')) {
    if (keys.length !== 1) throw Error();
    if (keys[0] === '$literal') return value.$literal;
    if (value.$callback !== 'args') throw Error();
    const fn = { callback(...args) {
      return { args, receiver: owner && this === owner ? 'owner' : null };
    } }.callback;
    callbacks.add(fn);
    if (owner) {
      if (!methods.has(owner)) methods.set(owner, new Map());
      methods.get(owner).set(key, fn);
    }
    return fn;
  }
  for (const k of keys) value[k] = hydrate(value[k], methods, Array.isArray(value) ? null : value, k);
  return value;
}

// Preserve JS values that JSON would silently turn into null or elide.
// Escape the reserved tag even when an application returns it verbatim.
const tag = (type, value) => ({ $js: type, value });
function normalize(value, seen = new Set(), observed) {
  if (value === undefined) return tag('undefined');
  if (typeof value === 'bigint') return tag('bigint', String(value));
  if (typeof value === 'number' && !Number.isFinite(value)) return tag(String(value));
  if (Object.is(value, -0)) return tag('-0');
  if (value === null || ['number', 'string', 'boolean'].includes(typeof value)) return value;
  if (callbacks.has(value) && Reflect.ownKeys(value).length === 2) return tag('callback', 'args');
  if (typeof value !== 'object' || seen.has(value) || seen.size >= 32) throw Error();
  if (value instanceof Date) return tag('date', value.toISOString());
  if (value instanceof RegExp) return tag('regexp', String(value));
  if (Buffer.isBuffer(value)) return tag('buffer', value.toString('base64'));
  if (ArrayBuffer.isView(value) && !(value instanceof DataView)) {
    if (value.length > 16_384) throw Error();
    return tag(value.constructor.name, Array.from(value, n => normalize(n, seen)));
  }
  seen.add(value);
  let result;
  if (value instanceof Map || value instanceof Set) {
    if (value.size > 4096) throw Error();
    result = tag(value instanceof Map ? 'map' : 'set', normalize([...value], seen));
  } else if (Array.isArray(value)) {
    if (value.length > 16_384) throw Error();
    result = Array.from(value, (v, i) => i in value ? normalize(v, seen, observed) : tag('hole'));
  } else {
    if (![Object.prototype, null].includes(Object.getPrototypeOf(value))) throw Error();
    result = Object.create(null);
    for (const key of Object.keys(value).sort()) {
      const item = value[key];
      // Only describe a replacement at its original fixture slot, and only
      // if this exact function was exercised by the detached invocation.
      result[key] = typeof item === 'function' && observed?.get(value)?.get(key) === item
        ? tag('observed-callable', key) : normalize(item, seen, observed);
    }
    if (Object.hasOwn(result, '$js')) result = tag('object', result);
  }
  seen.delete(value);
  return result;
}

async function observe({ fn, owner, instance, construct }, input, session) {
  if (Object.keys(input.kwargs ?? {}).length) return { kind: 'unsupported' };
  const args = input.args ?? [];
  const steps = input.then ?? [];
  const methods = new Map(), observed = new Map();
  if (input.typed) {
    try {
      hydrate(args, methods);
      for (const step of steps) hydrate(step.invoke, methods);
    } catch { return {kind: 'invalid_fixture'}; }
  }
  const state = () => normalize(steps.length ? {args, then: steps} : {args}, new Set(), observed);
  let before;
  try {
    before = JSON.stringify(state());
    if (construct && !Array.isArray(args[0])) return { kind: 'unsupported' };
  } catch { return { kind: 'unsupported' }; }
  let kind = 'return', value, iterable = false;
  try {
    if (instance) {
      const init = construct ? args[0] : [];
      const key = JSON.stringify(init);
      const ctor = owner;
      const prior = session?.get(ctor);
      if (prior?.key === key) owner = prior.instance;
      else {
        owner = new ctor(...init);
        session?.set(ctor, { key, instance: owner });
      }
    }
    value = await Reflect.apply(fn, owner, construct ? args.slice(1) : args);
    for (const step of steps) {
      fn = step.property && value != null
        ? Object.getOwnPropertyDescriptor(value, step.property)?.value : value;
      if (typeof fn !== 'function') return {kind: 'unsupported'};
      const original = methods.get(value)?.get(step.property);
      if (original && original !== fn) {
        if (!observed.has(value)) observed.set(value, new Map());
        observed.get(value).set(step.property, fn);
      }
      value = await Reflect.apply(fn, undefined, step.invoke);
    }
    if (['GeneratorFunction', 'AsyncGeneratorFunction'].includes(Object.getPrototypeOf(fn)?.constructor?.name)) {
      const items = [];
      for await (const item of value) {
        if (items.length >= 128) return { kind: 'unsupported' };
        items.push(item);
      }
      value = items;
      iterable = true;
    }
  } catch (err) {
    kind = 'throw';
    // As in Python, only compare exception types. Message wording and stack
    // locations often change in behavior-preserving edits.
    value = err instanceof Error ? err.name : err;
  }
  try {
    const result = { kind, value: iterable ? tag('iterable', normalize(value)) : normalize(value) };
    try {
      const after = state();
      if (JSON.stringify(after) !== before) result.after = after;
    } catch {
      if (!input.typed) throw Error();
      result.opaque = true;
    }
    if (JSON.stringify(result).length <= 16_384) return result;
  } catch {
    // A cycle or an unsupported result is not evidence of a behavior change.
  }
  return { kind: 'unsupported' };
}

// Split at top-level commas only. Node's TS stripper preserves source offsets,
// letting us read annotations without needing the project's TypeScript compiler.
function parameters(js, source) {
  const arrow = /^(?:async\s+)?([\w$]+)\s*=>/.exec(js);
  if (arrow) return [arrow[1]];
  const params = [];
  let start = js.indexOf('(') + 1, depth = 0, quote;
  if (!start) return [];
  for (let i = start; i < js.length; i++) {
    const c = js[i];
    if (quote) {
      if (c === '\\') i++;
      else if (c === quote) quote = null;
    } else if ('"\'\x60'.includes(c)) quote = c;
    else if (c === '(' || c === '[' || c === '{') depth++;
    else if (depth === 0 && (c === ',' || c === ')')) {
      const param = source.slice(start, i).trim();
      if (param) params.push(param);
      if (c === ')') break;
      start = i + 1;
    } else if (c === ')' || c === ']' || c === '}') depth--;
  }
  return params;
}

// Derive nested JSON shapes from property access and object patterns. Build
// each object from its leaves to avoid assigning through a prototype chain.
function objectChoices(name, param, code, literals) {
  const fields = new Set();
  if (param.startsWith('{')) {
    for (const m of param.matchAll(/(?:^\{|,)\s*([\w$]+)/g)) {
      fields.add(m[1]);
      if (fields.size >= 8) break;
    }
  } else if (name) {
    for (const m of mask(code).matchAll(/\b([\w$]+)((?:\??\.[\w$]+){1,5})\b(?!\s*\()/g)) {
      if (m[1] !== name || m[2].endsWith('.length')) continue;
      fields.add(m[2].replaceAll('?', '').slice(1));
      if (fields.size >= 8) break;
    }
  }
  const generic = [{}, { a: 1 }, { value: 0 }, { id: 1, name: 'a' }];
  if (!fields.size) return generic;
  const result = [];
  for (const value of new Set([1, '', true, false, ...literals, 0, null, [], ['a']])) {
    const sample = Object.create(null);
    for (const field of fields) {
      const keys = field.split('.');
      let target = sample;
      for (const key of keys.slice(0, -1)) {
        if (!target[key] || Object.getPrototypeOf(target[key]) !== null) target[key] = Object.create(null);
        target = target[key];
      }
      target[keys.at(-1)] = value;
    }
    result.push(sample);
    if (result.length >= 24) break;
  }
  return [...result, ...generic];
}

// Follow direct copies and simple defaults only. In a conditional the
// non-default arm must return the very identifier being tested. A range
// check or transformation may make negatives and fractions safe to probe.
function countdownSource(expression) {
  const value = expression.trim().replace(/^\(([\s\S]+)\)$/, '$1').trim();
  const copy = /^([\w$]+)(?:\s*(?:\?\?|\|\|)\s*[\w$]+(?:\.length)?)?$/.exec(value);
  if (copy) return copy[1];
  const choice = /^([\s\S]+)\?\s*([\w$]+(?:\.length)?)\s*:\s*([\w$]+(?:\.length)?)$/.exec(value);
  if (!choice) return;
  const [, condition, yes, no] = choice;
  const test = condition.replace(/\s+/g, '').replace(/^\((.+)\)$/, '$1');
  if (test === yes || test === '!' + no) return test === yes ? yes : no;
  const compare = /^([\w$]+)([!=]==?)([\w$]+)$/.exec(test);
  if (!compare) return;
  const source = compare[2][0] === '!' ? yes : no;
  const other = compare[1] === source ? compare[3] : compare[3] === source ? compare[1] : undefined;
  if (['null', 'undefined', 'void0'].includes(other)) return source;
}

// A bare decrement condition reaches zero only from integers, and prefix
// decrement skips an initial zero. Trace up to three local declarations
// backwards, stopping on any intervening use, guard, or reassignment.
function countdownMinimum(name, body) {
  if (!name || !body.includes('--')) return;
  const code = mask(body);
  for (const m of code.matchAll(/\bwhile\s*\(\s*(?:--\s*([\w$]+)|([\w$]+)\s*--)\s*\)/g)) {
    let counter = m[1] ?? m[2];
    let prefix = code.slice(0, m.index);
    for (let depth = 0; counter && depth <= 3; depth++) {
      let index;
      for (const ref of prefix.matchAll(/[\w$]+/g)) {
        if (ref[0] !== counter || prefix[ref.index - 1] === '.') continue;
        if (index !== undefined) { index = undefined; break; }
        index = ref.index;
      }
      if (index === undefined) break;
      if (counter === name) return m[1] ? 1 : 0;
      const before = prefix.slice(0, index);
      if (!/\b(?:let|const|var)\s+(?:[^;,{}]{1,256},\s*)?$/.test(before)) break;
      const init = /^\s*=\s*([^;,{}]{1,512}?)(?=[;,]|$|\n\s*(?:let|const|var)\b)/.exec(prefix.slice(index + counter.length));
      if (!init) break;
      counter = countdownSource(init[1]);
      prefix = before;
    }
  }
}

function choices(param, body, helpers = '') {
  const name = param.match(/^[\w$]+/)?.[0] ?? '';
  const js = body + '\n' + helpers;

  const nums = [1, 0, -1, 2, 10];
  const strings = ['abc', '', ' ', 'a', '0', ' A ', 'é', 'a/b', 'a.b', 'a-b', 'a,b', '😀', 'A1', 'HTTP2Server', 'camelCase2', 'FOO42', '-1', '+1.5', '0.01'];
  const literals = [];
  for (const m of js.matchAll(/(?<![\w$])(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)(?![\w$])|(["'])([^"'\n\\]{1,64})\2/g)) {
    if (m[1]) {
      const n = Number(m[1]);
      if (Number.isSafeInteger(n)) {
        nums.push(n, n - 1, n + 1);
        literals.push(n, n - 1, n + 1);
      } else if (Number.isFinite(n)) {
        nums.push(n);
        literals.push(n);
      }
    } else {
      strings.push(m[3]);
      literals.push(m[3]);
    }
    if (nums.length + strings.length >= 96) break;
  }
  nums.push(0.5, -0.5, 100, 255, 256, 1024);
  const minimum = countdownMinimum(name, body);
  const bounded = n => Number.isInteger(n) && n >= minimum && n <= 1024;
  const arrays = [[], [1], [1, 2], [2, 1], [0, 1, 0], [-1, 0, 1], ['a', 'b'], ['']];
  if (/email/i.test(name)) strings.push('name@example.org', 'first.last+tag@example.org');
  if (/url|uri/i.test(name)) strings.push('https://example.org/', 'https://example.org/a?b=1#c');
  if (/date|time/i.test(name)) strings.push('2000-02-29', '1970-01-01T00:00:00Z');
  if (typed) {
    const annotation = /^(?:[\w$]+|\{[^{}]*\}|\[[^\]]*\])\s*\??\s*:\s*([\s\S]+)$/.exec(param);
    if (annotation) {
      const [type] = splitType(annotation[1], '=', true);
      if (!['any', 'unknown'].includes(type)) {
        const values = typedChoices(type, nums, strings);
        return minimum === undefined ? values : values.filter(bounded);
      }
    } else if (param.startsWith('...')) return [];
  }
  if (minimum !== undefined) return nums.filter(bounded);
  const objects = objectChoices(name, param, js, literals);
  if (param.startsWith('[')) return arrays;
  if (param.startsWith('{')) return objects;
  if (objects.length > 4) return objects;
  // Relational comparisons with numeric literals are stronger evidence
  // than a parameter name. Avoid JS coercions such as [1] >= 1.
  if (/^\w+$/.test(name) && new RegExp(String.raw`\b${name}\s*(?:>=?|<=?)\s*-?\d`).test(js)) return nums;
  if (/^(?:price|amount|cost|age|count|length|size|num|number|n|idx|index|limit|offset|width|height|rate|total)$/i.test(name)) return nums;
  if (/^(?:arr|list|items|values|nums|xs|array)$/i.test(name)) return arrays;
  if (/^(?:obj|opts|options|config|data|user)$/i.test(name)) return objects;
  if (/^(?:str|s|text|path|url|email|name|key|input|word|title|prefix|suffix)$/i.test(name) ||
      ['.trim(', '.split(', '.replace(', '.toLowerCase(', '.charAt('].some(s => js.includes(name + s))) {
    return strings;
  }
  if (/^(?:is|has|allow|use)[A-Z]/.test(name)) return [true, false];
  // Interleave domains. A long list of constants in one helper must not
  // exhaust the entire call budget before the first non-numeric input.
  const domains = [nums, strings, [true, false, null], arrays, objects];
  const mixed = [];
  for (let i = 0; i < Math.max(...domains.map(d => d.length)); i++) {
    for (const domain of domains) if (i < domain.length) mixed.push(domain[i]);
  }
  return mixed;
}

// Mask comments and strings while preserving source offsets. Use this only
// for locating candidates, never to turn expressions into literal arguments.
function mask(source) {
  return source.replace(/\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|\x60(?:\\[\s\S]|[^\x60\\])*\x60/g,
    text => text.replace(/[^\n]/g, ' ').replace(/^ /, text[0] === '/' ? ' ' : '?'));
}

function literalArgs(source) {
  // Quote bare object keys and accept trailing commas. Keep strings opaque
  // during both transformations. Dynamic values are rejected by JSON.parse.
  const json = source.replace(/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[,{]\s*[\w$]+(?=\s*:)|,\s*(?=[}\]]|$)/g, s => {
    if (s[0] === '"') return s;
    if (s[0] !== "'") {
      const key = s.slice(1).trim();
      if (key === '__proto__') throw Error();
      return key ? s[0] + JSON.stringify(key) : '';
    }
    return '"' + s.slice(1, -1).replace(/\\.|"/g, c => {
      if (c === "\\'") return "'";
      return c === '"' ? '\\"' : c;
    }) + '"';
  });
  return JSON.parse('[' + json + ']');
}

const imports = /\b(?:import\s+(\w+|\*\s+as\s+\w+|\{[^}]{1,1024}\})\s+from\s+|(?<![\w$.])(?:(?:const|let|var)\s+)?(\w+|\{[^}]{1,1024}\})\s*=\s*require\s*\(\s*)(["'])([^'"\n]+)\3/g;

// Only consider test files that explicitly import this exact module. Never
// execute tests. Bound the walk to colocated files and nearby test folders.
function nearbyTests() {
  const files = [];
  const dir = path.dirname(file);
  function scan(folder, depth) {
    if (depth > 5 || files.length >= 2048) return;
    const entries = fs.readdirSync(folder, { withFileTypes: true });
    for (const entry of entries) {
      const p = path.join(folder, entry.name);
      if (entry.isDirectory() && entry.name !== 'node_modules' &&
          (depth || /^(?:__tests__|tests?|specs?)$/.test(entry.name))) {
        scan(p, depth + 1);
      } else if (p !== file && entry.isFile() && /\.[cm]?[jt]s$/.test(entry.name) &&
                 (depth || (folder === dir && /(?:^|\.)(?:tests?|specs?)\./.test(entry.name)))) {
        files.push(p);
      }
    }
  }
  const packageDirs = new Map();
  const withoutExt = file.slice(0, -path.extname(file).length);
  for (let folder = dir; ; folder = path.dirname(folder)) {
    scan(folder, 0);
    try {
      const manifest = JSON.parse(fs.readFileSync(path.join(folder, 'package.json'), 'utf8'));
      const entry = path.resolve(folder, manifest.main || 'index');
      if (!manifest.exports && (entry === file || entry === withoutExt || path.join(entry, 'index') === withoutExt)) {
        packageDirs.set(folder, manifest.name);
      }
    } catch { /* A package manifest is optional. */ }
    if (folder === here || path.dirname(folder) === folder) break;
  }
  let budget = 4 << 20;
  const found = [];
  for (const p of files.sort()) {
    const size = fs.statSync(p).size;
    if (size > 256_000) continue;
    if ((budget -= size) < 0) break;
    const source = fs.readFileSync(p, 'utf8');
    const code = mask(source);
    for (const m of source.matchAll(imports)) {
      if (code[m.index] !== source[m.index]) continue;
      const target = path.resolve(path.dirname(p), m[4]);
      if (m[4].startsWith('.')) {
        if (target !== file && target !== withoutExt && path.join(target, 'index') !== withoutExt &&
            !packageDirs.has(target) && target.replace(/\.([cm]?)js$/, '.$1ts') !== file) continue;
      } else if (![...packageDirs.values()].includes(m[4])) continue;
      found.push({ source, code, binding: m[1] || m[2] });
    }
  }
  return found;
}

let tests;
function* testCalls(name, instance, construct) {
  if (!/^[\w$]+(?:\.[\w$]+)*$/.test(name)) return;
  const [base, ...rest] = name.split('.');
  if (construct) rest.splice(-2, 1);
  for (const { source, code, binding } of tests ??= nearbyTests()) {
    let local;
    if (binding.startsWith('{')) {
      for (const part of binding.slice(1, -1).split(',')) {
        const [exported, alias] = part.trim().split(/\s+as\s+|\s*:\s*/);
        if (exported === base) local = alias || exported;
      }
    } else {
      local = binding.split(/\s+as\s+/).at(-1);
      if (base !== 'default' || binding.startsWith('*')) local += '.' + base;
    }
    if (!local || !/^[\w$.]+$/.test(local)) continue;
    const escape = s => s.replaceAll('$', '\\$').replaceAll('.', '\\.');
    let callee = escape(local);
    if (instance) {
      const method = rest.at(-1);
      if (rest.length > 1) callee += '\\.' + escape(rest.slice(0, -1).join('.'));
      const init = construct ? '\\(([^()]{0,512})\\)' : '\\(\\s*\\)';
      callee = 'new\\s+' + callee + '\\s*' + init + '\\s*\\.\\s*' + escape(method);
    } else if (rest.length) callee += '\\.' + escape(rest.join('.'));
    const call = new RegExp('(?<![\\w$.])' + callee + '\\s*\\(([^()]{0,512})\\)', 'g');
    for (const m of code.matchAll(call)) {
      const end = m.index + m[0].length - 1;
      try {
        const args = literalArgs(source.slice(end - m.at(-1).length, end));
        if (construct) {
          const start = m.index + m[0].indexOf('(') + 1;
          args.unshift(literalArgs(source.slice(start, start + m[1].length)));
        }
        yield args;
      }
      catch { /* Dynamic expressions are not recorded calls. */ }
    }
  }
}

// Exercise a single formal parameter only when the body actually uses it
// as a callable, or binds computed properties named by variadic arguments.
function callbackExamples(param, code, nested) {
  if (!/^[\w$]+$/.test(param)) return [];
  const uses = pattern => {
    for (const m of code.matchAll(pattern)) if (m[1] === param) return true;
    return false;
  };
  const callback = {$callback: 'args'};
  const cases = [];
  function add(args, step) {
    cases.push({args, typed:true, source:'generated', ...(step && {then:[step]})});
  }
  if (uses(/(?<![\w$.])([\w$]+)\s*\.\s*(?:apply|call)\s*\(/g)) {
    const variadic = /\barguments\b/.test(code);
    const fixed = variadic ? [[], [1], ['left', 2]] : [[]];
    for (const prefix of fixed) {
      const args = [callback, ...prefix];
      if (!nested) add(args);
      else for (const invoke of [[], [3], ['right', 4]]) add(args, {invoke});
    }
  }
  // A helper may perform the binding. Require both the same computed
  // member and its owner as the first two arguments, followed by any
  // helper options. Require a return of the mutated argument.
  const wrapsOwnMethod = () => {
    if (!uses(/\breturn\s+([\w$]+)/g)) return false;
    const assigns = /(?<![\w$.])([\w$]+)\s*\[\s*([\w$]+)\s*\]\s*=\s*[\w$]+\s*\(\s*([\w$]+)\s*\[\s*([\w$]+)\s*\]\s*,\s*([\w$]+)\s*(?=[,)])/g;
    for (const [, owner, slot, source, key, receiver] of code.matchAll(assigns)) {
      if (owner === param && source === owner && receiver === owner && slot === key) return true;
    }
    return false;
  };
  const binds = /\bbind\s*\(/.test(code) &&
    uses(/(?<![\w$.])([\w$]+)\s*\[\s*[\w$]+(?:\s*\[[^\]]{1,64}\])?\s*\]\s*=(?!=|>)/g);
  if (/\barguments\b/.test(code) && (binds || wrapsOwnMethod())) {
    for (const invoke of [[], [3, 'right']]) {
      add([{run: callback}, 'run'], {property:'run', invoke});
    }
  }
  return cases;
}

function inputs(name, js, source, {fn, owner, instance, construct}, helpers, klassSource) {
  let arity = fn.length;
  const params = parameters(js, source);
  if (params.length > 12) return [];
  const cases = new Map();
  function add(args, source = 'generated') {
    const key = JSON.stringify(args);
    if (!cases.has(key) && cases.size < 96) cases.set(key, { args, source });
  }
  for (const args of testCalls(name, instance, construct)) {
    add(args, 'test');
    if (cases.size === 32) break;
  }
  const sets = params.map(p => choices(p, js, helpers));
  if (sets.some(s => !s.length)) return [...cases.values()];
  if (typed) {
    // Function.length ends at the first default, which can precede a
    // required parameter. Only omit a trailing run of optional arguments.
    const stripped = parameters(js, js);
    arity = params.length;
    while (arity > 0 && (/^[\w$]+\s*\?/.test(params[arity - 1]) ||
        splitType(stripped[arity - 1] ?? '', '=').length > 1)) arity--;
  }
  if (construct) {
    const klass = Function.prototype.toString.call(owner);
    const start = mask(klass).search(/\bconstructor\s*\(/);
    const ctor = klass.slice(start);
    const candidates = parameters(ctor, klassSource.slice(start)).map(p => choices(p, ctor));
    if (candidates.length > 12 || candidates.some(s => !s.length)) return [...cases.values()];
    sets.unshift(Array.from({length: 24}, (_, i) => candidates.map(s => s[i % s.length])));
    arity++;
  }
  const seed = sets.map(s => s[0]);
  add(seed);
  if (arity < sets.length) add(seed.slice(0, arity));
  // Exercise boundaries in each argument, equal arguments, then pairs.
  for (let i = 0; i < Math.max(0, ...sets.map(s => s.length)); i++) {
    if (cases.size >= 96) break;
    const row = sets.map(s => s[i % s.length]);
    add(row);
    if (arity < sets.length) add(row.slice(0, arity));
    sets.forEach((s, j) => {
      if (i < s.length) add(seed.map((v, k) => j === k ? s[i] : v));
    });
    if (sets.length === 2 && i < 5) {
      for (const b of sets[1].slice(0, 5)) add([sets[0][i % sets[0].length], b]);
    }
  }
  const direct = [...cases.values()];
  // A function object is opaque. Observe a direct returned closure through
  // its public call instead. Do not execute project code during generation.
  const code = mask(js);
  const nested = /(?:\breturn[ \t]+|=>\s*)((?:async\s+)?(?:function\s*\*?\s*[\w$]*\s*\(|(?:[\w$]+|\([^()]{0,256}\))\s*=>))/.exec(code);
  const examples = !typed && !construct && params.length === 1 ? callbackExamples(params[0], code, nested) : [];
  const probes = [...examples, ...direct];
  if (!nested) return probes;
  const offset = nested.index + nested[0].length - nested[1].length;
  const body = js.slice(offset);
  const inner = parameters(body, source.slice(offset));
  if (inner.length > 4) return probes;
  const domains = inner.map(p => choices(p, body, helpers));
  if (domains.some(s => !s.length)) return probes;
  const calls = new Map();
  // Cover each inner boundary against a fixed factory, then vary both.
  for (let i = 0; i < 24; i++) {
    const invoke = domains.map(s => s[i % s.length]);
    for (const outer of [direct[0], direct[i % direct.length]]) {
      const call = {args: outer.args, source:'generated', then:[{invoke}]};
      calls.set(JSON.stringify(call), call);
    }
  }
  return [...probes, ...calls.values()];
}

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
