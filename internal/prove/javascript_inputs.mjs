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

// A scan that advances by the match length may never advance on an
// empty needle. Keep explicit calls and guarded boundary checks intact.
function searchStep(name, body) {
  if (!name || name.length > 128 || !body.includes('indexOf')) return;
  const code = mask(body);
  const loop = code.search(/\b(?:for|while|do)\b/);
  if (loop < 0) return;
  const prefix = code.slice(0, loop);
  const id = name.replaceAll('$', '\\$');
  const guarded = ref => new RegExp(String.raw`\bif\s*\([^)]*(?<![\w$.])${ref}(?![\w$])`).test(prefix);
  if (guarded(id)) return;
  const search = new RegExp(String.raw`(?:(?<![\w$.])([\w$]{1,96})\s*)?\.indexOf\s*\(\s*${id}\s*[,)]`).exec(code);
  if (!search) return;
  const advances = width => new RegExp(String.raw`\+\s*=?\s*${width}(?![\w$])`).test(code.slice(loop));
  if (advances(id + '\\.length')) return search;
  // Require one local copy of the exact match length. Leave a conditional,
  // a checked width or a reassignment alone. It could make zero valid.
  const local = new RegExp(String.raw`\b(?:const|var|let)\s+([\w$]+)\s*=\s*${id}\.length[ \t]*(?=[;,\n])`).exec(prefix);
  if (!local || local[1].length > 128 || !code.slice(loop).includes('.slice(')) return;
  const width = local[1].replaceAll('$','\\$');
  const uses = new RegExp(String.raw`(?<![\w$.])${width}(?![\w$])`, 'g');
  if (prefix.match(uses)?.length !== 1 || guarded(width)) return;
  const write = new RegExp(String.raw`(?<![\w$.])${width}\s*(?:[*/+%-]?=(?!=)|\+\+|--)`);
  if (advances(width) && !write.test(code.slice(loop))) return search;
}

// Vary the location and number of matches together. Independent changes
// to text and token rarely exercise both the loop and a nonempty suffix.
function searchExamples(params, js, sets, add) {
  if (!js.includes('indexOf') || params.length < 2) return;
  const names = params.map(p => /^([\w$]+)\s*(?::\s*string\s*)?$/.exec(p)?.[1]);
  for (const [i, name] of names.entries()) {
    const match = searchStep(name, js);
    if (!match?.[1]) continue;
    const j = names.indexOf(match[1]);
    if (i === j || j < 0 || !sets[i]?.includes('a') || !sets[j]?.includes('abc')) continue;
    for (const value of ['aa', 'aba', 'baac']) {
      const args = sets.map(d => d[0]);
      args[i] = 'a';
      args[j] = value;
      add(args);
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
  const scan = searchStep(name, body);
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
        if (scan) return values.filter(v => typeof v === 'string' && v.length);
        return minimum === undefined ? values : values.filter(bounded);
      }
    } else if (param.startsWith('...')) return [];
  }
  if (minimum !== undefined) return nums.filter(bounded);
  if (scan) return strings.filter(Boolean);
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
function mask(source, commentsOnly = false) {
  return source.replace(/\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|\x60(?:\\[\s\S]|[^\x60\\])*\x60/g,
    text => commentsOnly && text[0] !== '/' ? text : text.replace(/[^\n]/g, ' ').replace(/^ /, text[0] === '/' ? ' ' : '?'));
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
    let js = source;
    if (/\.[cm]?ts$/.test(p) && /\bnew\s/.test(source)) {
      try {
        const erased = nodeModule.stripTypeScriptTypes(source);
        if (erased.length === source.length) js = erased;
      } catch { /* Unsupported syntax. Only accept plain literal calls. */ }
    }
    const code = mask(js);
    for (const m of source.matchAll(imports)) {
      if (code[m.index] !== source[m.index]) continue;
      const target = path.resolve(path.dirname(p), m[4]);
      if (m[4].startsWith('.')) {
        if (target !== file && /\.[cm]?js$/.test(target) && fs.existsSync(target)) continue;
        if (target !== file && target !== withoutExt && path.join(target, 'index') !== withoutExt &&
            !packageDirs.has(target) && target.replace(/\.([cm]?)js$/, '.$1ts') !== file) continue;
      } else if (![...packageDirs.values()].includes(m[4])) continue;
      const end = m.index + m[0].length;
      const direct = /^const\s/.test(m[0]) && /^\s*\)[ \t]*(?:;|$|\r?\n(?!\s*[.?(+\x5b]))/.test(code.slice(end));
      let limit = code.length;
      if (direct) {
        let depth = 0;
        for (const brace of code.slice(end).matchAll(/[{}]/g)) {
          if ((depth += brace[0] === '{' ? 1 : -1) < 0) { limit = end + brace.index; break; }
        }
      }
      const imported = (m[1] || direct) ? [m.index, end, limit] : null;
      found.push({ source, code, binding: m[1] || m[2], imported });
    }
  }
  return found;
}

// A constructor name may be shadowed inside a test helper or replaced
// after import. Require every reference outside this import to be a new
// expression. Never follow a secondary binding or guess through a mutation.
function unambiguousConstructor(code, root, imported) {
  if (!imported) return false;
  const refs = new RegExp('(?<![\\w$.])' + root + '(?![\\w$])', 'g');
  for (const m of code.matchAll(refs)) {
    if (m.index >= imported[0] && m.index < imported[1]) continue;
    if (!/(?:^|[^\w$.])new\s+$/.test(code.slice(Math.max(0,m.index - 64), m.index))) return false;
  }
  return true;
}

let tests;
function* testCalls(name, instance, construct) {
  if (!/^[\w$]+(?:\.[\w$]+)*$/.test(name)) return;
  const [base, ...rest] = name.split('.');
  if (construct) rest.splice(-2, 1);
  for (const { source, code, binding, imported } of tests ??= nearbyTests()) {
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
    let callee = escape(local), adjacent;
    if (instance) {
      const method = rest.at(-1);
      if (rest.length > 1) callee += '\\.' + escape(rest.slice(0, -1).join('.'));
      const init = construct ? '\\(([^()]{0,512})\\)' : '\\(\\s*\\)';
      const create = 'new\\s+' + callee + '\\s*' + init;
      const invoke = '\\s*\\.\\s*' + escape(method);
      callee = create + invoke;
      if (unambiguousConstructor(code, escape(local.split('.')[0]), imported)) {
        // Require the very next statement to use this receiver directly.
        const bind = '(?:^|(?<=[;{}]))[ \\t]*const\\s+([a-zA-Z_$][\\w$]{0,127})\\s*=\\s*';
        const boundary = '(?:\\s*;\\s*|[ \\t]*\\r?\\n\\s*)';
        const check = '(?:(?:expect|assert(?:\\.(?:strictEqual|deepStrictEqual|equal|deepEqual|ok))?)\\s*\\(\\s*)?';
        adjacent = bind + create + boundary + check + '(?:await\\s+)?\\1' + invoke;
      }
    } else if (rest.length) callee += '\\.' + escape(rest.join('.'));
    const patterns = ['(?<![\\w$.])' + callee];
    if (adjacent) patterns.push(adjacent);
    for (const pattern of patterns) for (const m of code.matchAll(new RegExp(pattern + '\\s*\\(([^()]{0,512})\\)', 'gm'))) {
      if (pattern === adjacent && (m.index < imported[1] || m.index >= imported[2])) continue;
      const end = m.index + m[0].length - 1;
      try {
        const args = literalArgs(source.slice(end - m.at(-1).length, end));
        if (construct) {
          const start = m.index + m[0].indexOf('(') + 1;
          args.unshift(literalArgs(source.slice(start, start + m.at(-2).length)));
        }
        yield args;
      } catch { /* Dynamic expressions are not recorded calls. */ }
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

// A public factory may forward its arguments in a different order to a
// sibling factory. Resolve one unambiguous exported helper, using only its
// source. Execute the wrapper and its result, never the helper in isolation.
function delegatedCallbacks(params, code) {
  if (code.length > 4096 || !params.every(p => /^[\w$]+$/.test(p))) return [];
  const call = /(?:\breturn[ \t]+|=>\s*)(?:[\w$]+\s*\.\s*)?([\w$]+)\s*\(([\w$,\s]{1,512})\)\s*;?\s*}?\s*$/.exec(code);
  if (!call) return [];
  const forwarded = call[2].split(',').map(s => s.trim());
  if (forwarded.some(p => !params.includes(p))) return [];
  const candidates = new Set();
  for (const [name, entry] of functions) {
    if (!entry.instance && (name === call[1] || name.endsWith('.' + call[1]))) candidates.add(entry.fn);
    if (candidates.size > 1) return [];
  }
  if (!candidates.size) return [];
  const js = Function.prototype.toString.call([...candidates][0]);
  if (js.length > 16384) return [];
  const body = mask(js);
  const closure = /\breturn[ \t]+(?:function\b|(?:[\w$]+|\([^()]{0,256}\))\s*=>)/.exec(body);
  if (!closure) return [];
  const names = parameters(js, js);
  const callbacks = new Set();
  for (const [, name] of body.slice(closure.index).matchAll(/(?<![\w$.])([\w$]+)\s*\.\s*(?:call|apply)\s*\(/g)) {
    const param = forwarded[names.indexOf(name)];
    if (param) callbacks.add(param);
  }
  return [...callbacks];
}

// An unsupported optional type can still be omitted. A default before
// a required argument cannot. Apply the same rule to constructor calls.
function argumentSets(params, js, helpers, arity) {
  const sets = params.map(p => choices(p, js, helpers));
  if (typed) {
    const stripped = parameters(js, js);
    arity = params.length;
    while (arity > 0 && (/^[\w$]+\s*\?/.test(params[arity - 1]) ||
        splitType(stripped[arity - 1] ?? '', '=').length > 1)) arity--;
    const unsupported = sets.findIndex(s => !s.length);
    if (unsupported >= arity) sets.length = unsupported;
  }
  return {sets, arity};
}

// Keep unrelated defaults intact. Assigning one value to every accessed
// field can make a valid options object fail a string or locale check.
// Recognize local destructuring and flat defaults overridden by a final
// spread. Only flip explicit boolean literals, never execute initializers.
function optionVariants(params, js, seed, construct) {
  const positions = new Map(), variants = [];
  function add(index, fields, destructured) {
    if (index === undefined || variants.length >= 4) return;
    const defaults = new Map();
    for (const field of fields) {
      const m = destructured
        ? /^([\w$]+)(?:\s*:\s*[\w$]+)?\s*=\s*(true|false)$/.exec(field)
        : /^([\w$]+)\s*:\s*(true|false)$/.exec(field);
      if (m && m[1] !== '__proto__') defaults.set(m[1], m[2] === 'false');
    }
    if (!defaults.size) return;
    function patch(value) {
      const args = seed.slice();
      args[index] = value;
      variants.push({index, args});
    }
    patch({});
    for (const [key, flipped] of defaults) {
      if (variants.length >= 4) break;
      patch({[key]:flipped});
    }
  }
  params.forEach((p, i) => {
    const index = i + (construct ? 1 : 0);
    const param = mask(p).trim();
    const name = /^([\w$]+)\s*(?:=|$)/.exec(param);
    if (name) positions.set(name[1], index);
    const pattern = /^\{([^{}]{1,1024})\}\s*(?:=|$)/.exec(param);
    if (pattern) add(index, splitType(pattern[1], ','), true);
  });
  const code = mask(js.slice(0, 65536));
  for (const m of code.matchAll(/\{([^{}]{1,1024})\}/g)) {
    if (variants.length >= 4) break;
    if (!/\b(?:true|false)\b/.test(m[1])) continue;
    const fields = splitType(m[1], ',').filter(Boolean);
    const spread = /^\.\.\.\s*([\w$]+)$/.exec(fields.at(-1));
    if (spread) add(positions.get(spread[1]), fields.slice(0, -1), false);
    else if (/\b(?:const|let|var)\s*$/.test(code.slice(Math.max(0, m.index - 64), m.index))) {
      const rhs = /^\s*=\s*([\w$]+)(?=[ \t]*(?:[,;}\n]|$))/.exec(code.slice(m.index + m[0].length));
      if (rhs) add(positions.get(rhs[1]), fields, true);
    }
  }
  return variants;
}

// A single token or scalar misses interactions such as an acronym next
// to a digit, or an empty line inside text with a formatting flag enabled.
// Append at most eight calls after ordinary sampling. Use existing domains
// so a bounded countdown, literal union or constructor is never widened.
function boundaryInteractions(params, sets, js, construct, cases, helpers) {
  const source = (js + '\n' + helpers).slice(0, 65536);
  const code = mask(source);
  const text = /\.(?:replace(?:All)?|split|to(?:Locale)?(?:Lower|Upper)Case|match(?:All)?)\s*\(/.test(code);
  const lines = /\\[nr]|\b(?:line|lines|newline|eol)\b/i.test(source);
  const arithmetic = /\b(?:Math|Number)\s*(?:\.|\[)|\.to(?:Fixed|Precision|Exponential)\s*\(/.test(code) ||
    /\b(?:Number|parseFloat)\s*\(|\b(?:precision|decimals|fractionDigits)\b/.test(code);
  if (!text && !lines && !arithmetic) return;
  const seed = sets.map(s => s[0]);
  const flags = sets.map((domain, i) => {
    if (construct && i === 0) return seed[i];
    if (domain.includes(true) && domain.every(v => typeof v === 'boolean')) return true;
    if (domain.every(v => v && typeof v === 'object' && !Array.isArray(v))) {
      const enabled = domain.find(v => Object.values(v).includes(true));
      if (enabled) return enabled;
    }
    return seed[i];
  });
  const variants = !typed && (text || lines) && params.length > 1
    ? optionVariants(params, js, seed, construct) : [];
  const extra = [];
  const limit = cases.size + 8;
  for (let i = construct ? 1 : 0; i < sets.length && cases.size < limit; i++) {
    const param = params[i - (construct ? 1 : 0)];
    const allows = (kind, sample) => sets[i].includes(sample) &&
      (!typed || new RegExp(String.raw`^[\w$]+\s*\??\s*:\s*${kind}\s*(?:=|$)`).test(param));
    function probe(value, base = seed) {
      if (typeof value === 'string' && base === seed) {
        for (const variant of variants) {
          if (i === variant.index || extra.length >= 8) continue;
          const args = variant.args.slice();
          args[i] = value;
          extra.push(args);
        }
      }
      const args = base.slice();
      args[i] = value;
      const key = JSON.stringify(args);
      if (cases.size < limit && !cases.has(key)) cases.set(key, {args, source:'generated'});
    }
    if ((text || lines) && allows('string', 'abc')) {
      if (lines) {
        for (const eol of ['\n', '\r\n', '\r']) {
          const body = ['first', '', 'last'].join(eol);
          probe(body, flags);
          probe(body);
        }
      }
      if (text) {
        for (const separator of ['-', '_', '.']) probe(['HTTP2', 'v3X', 'alphaBeta', 'json4D'].join(separator));
      }
    }
    if (arithmetic && allows('number', 0.5)) {
      for (const n of [Number.EPSILON, -Number.EPSILON, 0.1 + 0.2]) probe(n);
    }
  }
  // Keep all existing probes in their original order, then append at
  // most eight option combinations for APIs declaring boolean defaults.
  for (const args of extra) {
    const key = JSON.stringify(args);
    if (!cases.has(key)) cases.set(key, {args, source:'generated'});
  }
}

// A callable and a push method are the structural clues for a queue.
// Only a complete worker trace at runtime can confirm the candidate. For
// delegated factories that hide push, retain conventional API names as hints.
function queueExamples(params, code) {
  if (params.length < 1 || params.length > 3 || code.length > 65536) return [];
  const names = params.map(p => p.split('=', 1)[0].trim());
  if (names.some(n => !/^[a-zA-Z_$][\w$]*$/.test(n))) return [];
  const conventional = ['worker,concurrency','worker,concurrency,payload','worker,payload'].includes(names.join(','));
  const widths = new Set();
  for (const m of code.matchAll(/\bpush\s*(?:[:=]\s*(?:async\s+)?(?:function\s*[\w$]*)?\s*)?\(([^()]{1,256})\)\s*(?:=>|\{)/g)) {
    const fields = m[1].split(',');
    if (fields.every(field => /^\s*[\w$]+\s*$/.test(field))) widths.add(fields.length);
  }
  if (widths.size > 1) return [];
  const [width] = widths;
  if (width !== undefined && width !== 2 && width !== 3) return [];
  if (!conventional) {
    if (!width) return [];
    const first = names[0].replaceAll('$','\\$');
    const body = code.slice(code.indexOf(')') + 1);
    const use = new RegExp('(?<![\\w$.])'+first+'\\s*\\(|\\(\\s*'+first+'\\s*[,)]');
    if (!use.test(body)) return [];
  }
  const rows = params.length === 1 ? [[]] : params.length === 3 ? [[1,1], [1,2], [2,1]] : [[1], [2]];
  if (params.length === 3 && params[2].includes('=')) rows.push([1]);
  if (params.length > 1 && params.slice(1).every(p => p.includes('='))) rows.push([]);
  // Pin the push signature in the input. Looking at the queue's arity
  // during replay could silently change the calls between revisions.
  const priority = width === 3;
  const tasks = priority ? {$queue:[1,2,3], priorities:[3,2,1]} : {$queue:[1,2]};
  return rows.map(values => ({
    args:[tasks, ...values], typed:true, source:'generated'
  }));
}

// Probe a prototype through the factory that exposes it. Use the factory's
// own argument domains and verify the actual receiver at execution time.
function factoryExamples(factory, owner, code, calls) {
  if (!factory || !calls.length || !/\bthis\b/.test(code)) return [];
  const hook = name => typeof Object.getOwnPropertyDescriptor(owner, name)?.value === 'function';
  if (!hook('toJSON') && !hook('valueOf')) return [];
  const body = Function.prototype.toString.call(factory.fn);
  if (body.length > 65536 || body.includes('[native code]')) return [];
  const names = parameters(body, body);
  if (names.length > 12) return [];
  const domains = names.map(p => choices(p, body));
  if (domains.some(d => !d.length)) return [];
  const seeds = [0, 1, 2, 3, 4].map(i => domains.map(d => d[i % d.length]));
  // Function.length includes optional arguments in untyped code. Try short
  // prefixes before guessing all trailing options, even without JS defaults.
  if (names.length > 1) {
    const first = seeds[0];
    seeds.unshift(first.slice(0, 1), [1], [0], first.slice(0, 2));
  }
  // Keep the primary value explicit. Omitting it can substitute the
  // current time, a random ID or another process-specific default.
  if (factory.fn.length > 0 && factory.fn.length < names.length)
    seeds.push(domains.slice(0, factory.fn.length).map(d => d[0]));
  const result = new Map();
  for (let i = 0; i < Math.max(calls.length, seeds.length) && result.size < 32; i++) {
    const args = calls[i % calls.length].args;
    for (const init of [seeds[0], seeds[i % seeds.length]]) {
      const call = {args:[{$factory:init}, ...args], typed:true, source:'generated'};
      const key = JSON.stringify(call);
      if (key.length <= 4096) result.set(key, call);
    }
  }
  return [...result.values()];
}

// A directly called parameter needs a function rather than a JSON value.
// Keep ordinary probes too. A callback may be optional or have an overload.
function directCallbacks(params, js, helpers) {
  const code = mask(js);
  if (!params.length || code.length > 65536) return [];
  const arrow = /^(?:async\s+)?[\w$]+\s*=>/.exec(code);
  const body = code.slice(arrow ? arrow[0].length : code.indexOf(')') + 1);
  // Don't infer from a nested closure or object method. It could bind
  // a parameter of its own, or require a later call on a returned object.
  if (/\bfunction\b|=>|\breturn\s+\{|(?:[,{?]\s*)[\w$]+\s*\([^()]{0,256}\)\s*\{/.test(body.replace(/^\s*=>/, ''))) return [];
  const called = new Set();
  for (const [, fn] of body.matchAll(/(?<![\w$.])([\w$]+)\s*(?:\?\.\s*)?\(/g)) called.add(fn);
  const slots = params.map(p => {
    const m = /^([\w$]+)(?:\s*\??\s*:\s*\([^()]*\)\s*=>\s*void)?$/.exec(p);
    return m && called.has(m[1]);
  });
  if (!slots.some(Boolean)) return [];
  const domains = params.map((p,i) => slots[i] ? [{$callback:'trace'}] : choices(p,js,helpers));
  if (domains.some(d => !d.length)) return [];
  const result = [];
  for (let i=0; i<Math.min(16,Math.max(...domains.map(d=>d.length))); i++) {
    const args = domains.map(d => d[i % d.length]);
    result.push({args, typed:true, source:'generated'});
  }
  return result;
}

function inputs(name, js, source, {fn, owner, instance, construct, prototypeMethod, hints, factory}, helpers, klassSource) {
  const params = hints?.params ?? parameters(js, source);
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
  let {sets, arity} = argumentSets(params, js, helpers, fn.length);
  const traced = !construct && !hints ? directCallbacks(params, js, helpers) : [];
  if (sets.some(s => !s.length)) return [...cases.values(), ...traced];
  // Getter/setter pairs often share one method. Probe the getter only
  // where the implementation explicitly branches on an omitted value.
  if (!typed && instance && params.length === 1 && /^[\w$]+$/.test(params[0])) {
    const id = params[0].replaceAll('$', '\\$');
    if (new RegExp(String.raw`\barguments\s*\.\s*length\b|(?<![\w$.])${id}\s*[!=]==?\s*(?:null|undefined)\b`).test(mask(js)))
      arity = 0;
  }
  if (construct) {
    const klass = Function.prototype.toString.call(owner);
    const start = prototypeMethod ? 0 : mask(klass).search(/\bconstructor\s*\(/);
    const ctor = klass.slice(start);
    const init = hints?.constructorParams ?? parameters(ctor, klassSource.slice(start));
    if (init.length > 12) return [...cases.values()];
    const {sets:candidates, arity:required} = argumentSets(init, ctor, '', owner.length);
    if (candidates.some(s => !s.length)) return [...cases.values()];
    const rows = Array.from({length: 24}, (_, i) => candidates.map(s => s[i % s.length]));
    if (typed && required < candidates.length) rows.splice(1, 0, rows[0].slice(0, required));
    sets.unshift(rows);
    arity++;
  }
  const seed = sets.map(s => s[0]);
  add(seed);
  if (arity < sets.length) add(seed.slice(0, arity));
  if (!construct) searchExamples(params, js, sets, add);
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
  if (!typed && !instance && !construct) {
    examples.push(...queueExamples(params, code));
    examples.push(...factoryExamples(factory, owner, code, direct));
  }
  if (!typed && !construct && params.length > 1) {
    const callbacks = new Set();
    for (const [, callee] of code.matchAll(/(?<![\w$.])([\w$]+)\s*\.\s*(?:call|apply)\s*\(/g)) {
      if (params.includes(callee)) callbacks.add(callee);
    }
    const delegated = !nested && !callbacks.size;
    if (delegated) {
      for (const p of delegatedCallbacks(params, code)) callbacks.add(p);
    }
    if (callbacks.size) {
      const limit = Math.min(delegated ? 4 : 16, Math.max(...sets.map(s => s.length)));
      const invocations = delegated ? [[], [3], ['right', 4]] : nested ? [[]] : [null];
      for (let i = 0; i < limit; i++) {
        const args = params.map((p, j) => callbacks.has(p) ? {$callback:'args'} : sets[j][i % sets[j].length]);
        for (const invoke of invocations) {
          examples.push({args, typed:true, source:'generated', ...(invoke && {then:[{invoke}]})});
        }
      }
    }
  }
  boundaryInteractions(params, sets, js, construct, cases, helpers);
  const probes = [...examples, ...traced, ...cases.values()];
  let offset;
  if (nested) offset = nested.index + nested[0].length - nested[1].length;
  else {
    // A factory can attach additional methods before returning a named
    // closure. Invoke the actual return value, never the private binding.
    const declarations = new Map();
    const open = code.indexOf('{');
    for (const m of code.matchAll(/\b(?:function\s+([\w$]+)\s*\(|return[ \t]+([\w$]+)\s*(?:;|}))/g)) {
      if (m.index <= open) continue;
      if (m[1] && declarations.size < 64) declarations.set(m[1], m.index);
      if (declarations.has(m[2])) { offset = declarations.get(m[2]); break; }
    }
  }
  if (offset === undefined) return probes;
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
