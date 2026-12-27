import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import * as nodeModule from 'node:module';

const request = JSON.parse(fs.readFileSync(0, 'utf8'));
const file = fs.realpathSync(request.path);
const here = process.cwd();
const relative = path.relative(here, file);
if (relative.startsWith('..' + path.sep) || path.isAbsolute(relative)) throw Error('invalid module path');

// Keep module logging out of the JSON response, including import-time output.
process.stdout.write = process.stderr.write.bind(process.stderr);
const namespace = await import(pathToFileURL(file).href);
const functions = new Map();
function collect(owner, name) {
  const fn = Object.getOwnPropertyDescriptor(owner, name)?.value;
  if (typeof fn !== 'function' || name === 'module.exports') return;
  if (!/^class\b/.test(Function.prototype.toString.call(fn))) {
    functions.set(name, { fn, owner });
    return;
  }
  // Inspect descriptors instead of invoking getters. Never construct an
  // instance during discovery or guess arguments to a required constructor.
  for (const receiver of fn.length ? [fn] : [fn, fn.prototype]) {
    for (const key of Object.getOwnPropertyNames(receiver)) {
      if (key === 'constructor' || !/^[\w$]+$/.test(key)) continue;
      const method = Object.getOwnPropertyDescriptor(receiver, key).value;
      if (typeof method !== 'function') continue;
      const instance = receiver !== fn;
      const prefix = instance && functions.has(name + '.' + key) ? name + '.prototype' : name;
      functions.set(prefix + '.' + key, { fn: method, owner: fn, instance });
    }
  }
}
for (const name of Object.keys(namespace)) collect(namespace, name);
// Dynamic import of CommonJS sometimes exposes only a default object.
if (namespace.default && typeof namespace.default === 'object') {
  for (const name of Object.keys(namespace.default)) collect(namespace.default, name);
}

// Preserve JS values that JSON would silently turn into null or elide.
// Escape the reserved tag even when an application returns it verbatim.
const tag = (type, value) => ({ $js: type, value });
function normalize(value, seen = new Set()) {
  if (value === undefined) return tag('undefined');
  if (typeof value === 'bigint') return tag('bigint', String(value));
  if (typeof value === 'number' && !Number.isFinite(value)) return tag(String(value));
  if (Object.is(value, -0)) return tag('-0');
  if (value === null || ['number', 'string', 'boolean'].includes(typeof value)) return value;
  if (typeof value !== 'object' || seen.has(value) || seen.size >= 32) throw Error();
  if (value instanceof Date) return tag('date', value.toISOString());
  if (value instanceof RegExp) return tag('regexp', String(value));
  if (Buffer.isBuffer(value)) return tag('buffer', value.toString('base64'));
  seen.add(value);
  let result;
  if (Array.isArray(value)) {
    if (value.length > 16_384) throw Error();
    result = Array.from(value, (v, i) => i in value ? normalize(v, seen) : tag('hole'));
  } else {
    if (![Object.prototype, null].includes(Object.getPrototypeOf(value))) throw Error();
    result = Object.create(null);
    for (const key of Object.keys(value).sort()) result[key] = normalize(value[key], seen);
    if (Object.hasOwn(result, '$js')) result = tag('object', result);
  }
  seen.delete(value);
  return result;
}

async function observe({ fn, owner, instance }, input) {
  if (Object.keys(input.kwargs ?? {}).length) return { kind: 'unsupported' };
  const args = input.args ?? [];
  let before;
  try {
    before = JSON.stringify(normalize(args));
    if (instance) owner = new owner();
  }
  catch { return { kind: 'unsupported' }; }
  let kind = 'return', value;
  try {
    value = await Reflect.apply(fn, owner, args);
  } catch (err) {
    kind = 'throw';
    // As in Python, only compare exception types. Message wording and stack
    // locations often change in behavior-preserving edits.
    value = err instanceof Error ? err.name : err;
  }
  try {
    const after = normalize(args);
    const result = { kind, value: normalize(value) };
    if (JSON.stringify(after) !== before) result.after = { args: after };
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

function choices(param, js) {
  const name = param.match(/^[\w$]+/)?.[0] ?? '';
  const type = param.split(':')[1]?.split('=')[0].trim() ?? '';
  const nums = [1, 0, -1, 2, 10];
  const strings = ['abc', '', ' ', 'a', '0', ' A ', 'é', 'a/b', 'a.b', 'a-b', 'a,b', '😀'];
  for (const m of js.matchAll(/(?<![\w$])(-?\d+(?:\.\d+)?)(?![\w$])|(["'])([^"'\n\\]{1,64})\2/g)) {
    if (m[1]) {
      const n = Number(m[1]);
      if (Number.isSafeInteger(n)) nums.push(n, n - 1, n + 1);
    } else strings.push(m[3]);
    if (nums.length + strings.length >= 96) break;
  }
  nums.push(0.5, -0.5, 100, 255, 256, 1024);
  const arrays = [[], [1], [1, 2], [2, 1], [0, 1, 0], [-1, 0, 1], ['a', 'b'], ['']];
  const objects = [{}, { a: 1 }, { value: 0 }, { id: 1, name: 'a' }];
  for (const m of js.matchAll(/\b(\w+)\.(\w+)\b(?!\s*\()/g)) {
    if (m[1] === name && m[2] !== 'length') objects.push({ [m[2]]: 1 }, { [m[2]]: '' });
    if (objects.length > 16) break;
  }
  if (/\[\]|Array</.test(type) || param.startsWith('[')) {
    if (/number/.test(type)) return arrays.slice(0, 6);
    if (/string/.test(type)) return [[], ['a'], ['a', 'b'], [''], ['a', 'a']];
    return arrays;
  }
  if (param.startsWith('{') || type.startsWith('{') || type === 'object') return objects;
  if (type === 'boolean') return [true, false];
  if (/(?:^|\W)(?:number|Number)\b/.test(type)) return nums;
  if (/(?:^|\W)(?:string|String)\b/.test(type)) return strings;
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
  return [...nums, ...strings, true, false, null, ...arrays, ...objects];
}

// Mask comments and strings while preserving source offsets. Use this only
// for locating candidates, never to turn expressions into literal arguments.
function mask(source) {
  return source.replace(/\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|\x60(?:\\[\s\S]|[^\x60\\])*\x60/g,
    text => text.replace(/[^\n]/g, ' ').replace(/^ /, text[0] === '/' ? ' ' : '?'));
}

function literalArgs(source) {
  const json = source.replace(/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'/g, s => {
    if (s[0] === '"') return s;
    return '"' + s.slice(1, -1).replace(/\\.|"/g, c => {
      if (c === "\\'") return "'";
      return c === '"' ? '\\"' : c;
    }) + '"';
  });
  return JSON.parse('[' + json + ']');
}

// Only consider test files that explicitly import this exact module. Never
// execute tests. Bound the walk to colocated files and nearby test folders.
function nearbyTests() {
  const files = [];
  const dir = path.dirname(file);
  function scan(folder, inTests) {
    const entries = fs.readdirSync(folder, { withFileTypes: true });
    for (const entry of entries) {
      const p = path.join(folder, entry.name);
      if (!inTests && entry.isDirectory() && /^(?:__tests__|tests?|specs?)$/.test(entry.name)) {
        scan(p, true);
      } else if (p !== file && entry.isFile() && /\.[cm]?[jt]s$/.test(entry.name) &&
                 (inTests || (folder === dir && /(?:^|\.)(?:test|spec)\./.test(entry.name)))) {
        files.push(p);
      }
    }
  }
  for (let folder = dir; ; folder = path.dirname(folder)) {
    scan(folder, false);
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
    const imports = /\b(?:import\s+(\w+|\*\s+as\s+\w+|\{[^}]{1,1024}\})\s+from\s+|(?:const|let|var)\s+(\w+|\{[^}]{1,1024}\})\s*=\s*require\s*\(\s*)(["'])(\.[^'"\n]+)\3/g;
    for (const m of source.matchAll(imports)) {
      if (code[m.index] !== source[m.index]) continue;
      const target = path.resolve(path.dirname(p), m[4]);
      const withoutExt = file.slice(0, -path.extname(file).length);
      if (target !== file && target !== withoutExt && path.join(target, 'index') !== withoutExt) continue;
      found.push({ source, code, binding: m[1] || m[2] });
    }
  }
  return found;
}

let tests;
function* testCalls(name, instance) {
  if (!/^[\w$]+(?:\.[\w$]+)*$/.test(name)) return;
  const [base, ...rest] = name.split('.');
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
    if (instance) callee = 'new\\s+' + callee + '\\s*\\(\\s*\\)';
    if (rest.length) callee += '\\.' + escape(rest.at(-1));
    const call = new RegExp('(?<![\\w$.])' + callee + '\\s*\\(([^()]{0,512})\\)', 'g');
    for (const m of code.matchAll(call)) {
      const end = m.index + m[0].length - 1;
      try { yield literalArgs(source.slice(end - m[1].length, end)); }
      catch { /* Dynamic expressions are not recorded calls. */ }
    }
  }
}

function inputs(name, js, source, arity, instance, helpers) {
  const params = parameters(js, source);
  if (params.length > 12) return [];
  const cases = new Map();
  function add(args, source = 'generated') {
    const key = JSON.stringify(args);
    if (!cases.has(key) && cases.size < 96) cases.set(key, { args, source });
  }
  for (const args of testCalls(name, instance)) {
    add(args, 'test');
    if (cases.size === 32) break;
  }
  const sets = params.map(p => choices(p, js + '\n' + helpers));
  const seed = sets.map(s => s[0]);
  add(seed);
  if (arity < params.length) add(seed.slice(0, arity));
  // Exercise boundaries in each argument, equal arguments, then pairs.
  for (let i = 0; i < Math.max(0, ...sets.map(s => s.length)); i++) {
    if (cases.size >= 96) break;
    const row = sets.map(s => s[i % s.length]);
    add(row);
    if (arity < params.length) add(row.slice(0, arity));
    sets.forEach((s, j) => {
      if (i < s.length) add(seed.map((v, k) => j === k ? s[i] : v));
    });
    if (sets.length === 2 && i < 5) {
      for (const b of sets[1].slice(0, 5)) add([sets[0][i % sets[0].length], b]);
    }
  }
  return [...cases.values()];
}

// Keep private helpers private. If a changed top-level function is called
// directly by an export, probe the real public caller with those boundaries.
function changedHelpers(js) {
  const masked = mask(js);
  const declarations = /^(?:async\s+)?function\s+([\w$]+)\s*\([^(){}]{0,512}\)\s*\{/gm;
  const helpers = [];
  for (const m of masked.matchAll(declarations)) {
    if (functions.has(m[1])) continue;
    let end = m.index + m[0].length;
    for (let depth = 1; depth && end < masked.length; end++) {
      if (masked[end] === '{') depth++;
      if (masked[end] === '}') depth--;
    }
    const start = masked.slice(0, m.index).split('\n').length;
    const body = js.slice(m.index, end);
    const last = start + body.split('\n').length - 1;
    if (request.lines?.some(n => start <= n && n <= last)) {
      const call = new RegExp('(?<![\\w$.])' + m[1].replaceAll('$', '\\$') + '\\s*\\(');
      helpers.push({ call, body });
    }
  }
  return helpers;
}

function discover() {
  const source = fs.readFileSync(file, 'utf8');
  const js = /\.[cm]?ts$/i.test(file) ? nodeModule.stripTypeScriptTypes(source) : source;
  const helpers = changedHelpers(js);
  const targets = [];
  for (const [name, { fn, owner, instance }] of functions) {
    const code = Function.prototype.toString.call(fn);
    const scope = instance === undefined ? js : Function.prototype.toString.call(owner);
    const parent = js.indexOf(scope);
    const inner = scope.indexOf(code);
    if (parent < 0 || inner < 0) continue; // re-export or generated function
    const offset = parent + inner;
    const start = js.slice(0, offset).split('\n').length;
    const end = start + code.split('\n').length - 1;
    const clean = mask(code);
    const related = helpers.filter(h => h.call.test(clean)).map(h => h.body).join('\n');
    if (!related && !request.lines?.some(n => start <= n && n <= end)) continue;
    const original = source.slice(offset, offset + code.length);
    targets.push({ name, inputs: inputs(name, code, original, fn.length, instance, related) });
  }
  return targets;
}

let result;
if (request.name === undefined) {
  result = discover();
} else {
  const target = functions.get(request.name);
  if (!target) throw Error('export unavailable');
  result = [];
  for (const input of request.inputs ?? []) result.push(await observe(target, input));
}
fs.writeFileSync(1, JSON.stringify(result));
process.exit(0);
