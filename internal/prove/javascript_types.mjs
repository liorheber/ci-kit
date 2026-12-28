// Bounded TypeScript subset. Unknown annotations yield no guesses, preserving
// explicit recordings and test literals. Only read declarations as text.
const aliases = new Map();

function splitType(source, separators, first = false) {
  const code = mask(source);
  const parts = [];
  let depth = 0, start = 0;
  for (let i = 0; i < code.length; i++) {
    const c = code[i];
    if ('{[<('.includes(c)) depth++;
    if ('}]>)'.includes(c)) depth--;
    if (!depth && separators.includes(c)) {
      parts.push(source.slice(start, i).trim());
      if (first) return parts;
      start = i + 1;
    }
  }
  parts.push(source.slice(start).trim());
  return parts;
}

function declarations(source, scope, exposed) {
  const pattern = /\b(?:interface\s+([\w$]+)\s*(?=\{)|type\s+([\w$]+)\s*=\s*)/g;
  const code = mask(source);
  for (const m of code.matchAll(pattern)) {
    const start = m.index + m[0].length;
    const [type] = splitType(source.slice(start, start + 4096), ';\n', true);
    const key = m[1] || m[2];
    if (exposed && /\bexport\s+$/.test(code.slice(Math.max(0, m.index - 40), m.index))) exposed.add(key);
    scope.set(key, {type:mask(type, true).trim(), scope});
    if (scope.size >= 256) break;
  }
}

// Follow one explicit named import into a local TS source. Keep nested
// aliases in their declaring scope, even when the caller reuses a name.
function* localTypeImports(source, origin, allowErasure = false) {
  const code = mask(source);
  const named = /\bimport\s+(?:type\s+)?\{([^{}]{1,2048})\}\s*from\s*(['"])([^'"?#\\\n]{1,512})\2/g;
  let budget = 16;
  for (const m of source.matchAll(named)) {
    if (code[m.index] !== 'i') continue;
    if (--budget < 0) break;
    const binding = {list:m[1], start:m.index + m[0].indexOf('{') + 1};
    if (allowErasure) {
      yield binding;
      continue;
    }
    if (!/^\.{1,2}\//.test(m[3])) continue;
    const base = path.resolve(path.dirname(origin), m[3]);
    if (!base.startsWith(here + path.sep) || base.includes(path.sep + 'node_modules' + path.sep)) continue;
    try {
      let target = base;
      if (!fs.existsSync(base) || !path.extname(base)) {
        if (/\.[cm]?js$/.test(base)) target = base.replace(/js$/, 'ts');
        else if (!path.extname(base)) {
          const choices = [base, base + '.ts', path.join(base, 'index.ts')].filter(p =>
            fs.statSync(p, {throwIfNoEntry:false})?.isFile());
          if (choices.length !== 1) continue;
          target = choices[0];
        }
      }
      if (!/\.[cm]?ts$/.test(target) || fs.realpathSync(target) !== target) continue;
      const stat = fs.statSync(target);
      if (!stat.isFile() || stat.size > 256_000) continue;
      const scope = new Map(), exposed = new Set();
      declarations(fs.readFileSync(target, 'utf8'), scope, exposed);
      yield {scope, exposed, ...binding};
    } catch { /* Unavailable types remain opaque. */ }
  }
}

function findAliases(source, origin = file) {
  declarations(source, aliases);
  for (const {scope, exposed, list} of localTypeImports(source, origin)) {
    for (const item of list.split(',')) {
      const [key, local = key] = item.trim().replace(/^type\s+/, '').split(/\s+as\s+/);
      if (exposed.has(key) && !aliases.has(local)) aliases.set(local, scope.get(key));
      if (aliases.size >= 256) return;
    }
  }
}

// Native stripping keeps normal named imports for interfaces, which no
// longer have a runtime export. By default require a local type declaration.
// With --resolve-js also allow types imported through barrels and packages.
// Require type syntax and no surviving reference, even in a template or
// dynamic expression. Keep the module import itself for side effects.
// Preserve columns for source maps and function signature recovery.
function eraseTypeBindings(js, source, origin, strippedInPlace = false) {
  // In strip mode Node replaces type syntax with whitespace. Check the
  // original token offsets, including nested generic arguments and mapped
  // types. A transform can move tokens, so it needs explicit type syntax.
  const original = js;
  const aligned = strippedInPlace && original.length === source.length;
  const syntax = mask(source);
  let budget = 128;
  for (const {exposed, list, start} of localTypeImports(js, origin, request.resolveJS)) {
    if (exposed && !exposed.size) continue;
    for (const m of list.matchAll(/[^,]+,?/g)) {
      const item = /^\s*([\w$]+)(?:\s+as\s+([\w$]+))?\s*,?$/.exec(m[0]);
      if (--budget < 0) return js;
      if (!item || (exposed && !exposed.has(item[1]))) continue;
      const id = (item[2] || item[1]).replaceAll('$', '\\$');
      const symbol = String.raw`(?<![\w$])${id}(?![\w$])`;
      if (aligned) {
        let stripped = false;
        for (const token of syntax.matchAll(new RegExp(symbol, 'g'))) {
          if (/^\s+$/.test(original.slice(token.index, token.index + token[0].length))) {
            stripped = true;
            break;
          }
        }
        if (!stripped) continue;
      } else if (!new RegExp(String.raw`(?:[:|&<]|\b(?:implements|extends|satisfies)\b)\s*${id}(?![\w$])`).test(syntax)) continue;
      const offset = start + m.index;
      const erased = js.slice(0, offset) + m[0].replace(/[^\r\n]/g,' ') + js.slice(offset + m[0].length);
      if (!new RegExp(symbol).test(erased)) js = erased;
    }
  }
  return js;
}

function typedChoices(annotation, nums, strings) {
  let budget = 64;
  function samples(type, depth = 0, scope = aliases) {
    if (--budget < 0 || depth > 8 || !type || type.length > 4096) return [];
    const nested = value => samples(value, depth + 1, scope);
    type = type.replace(/^readonly\s+/, '').trim();
    const union = splitType(type, '|');
    if (union.length > 1) return union.flatMap(nested);
    if (type === 'boolean') return [true, false];
    if (type === 'number') return nums;
    if (type === 'string') return strings;
    if (type === 'null') return [null];
    if (/^(?:true|false|-?\d+(\.\d+)?|"[^"]*"|'[^']*')$/.test(type)) {
      try { return literalArgs(type); } catch { return []; }
    }
    const alias = scope.get(type);
    if (alias) return samples(alias.type, depth + 1, alias.scope);
    if (type.startsWith('(') && type.endsWith(')')) return nested(type.slice(1, -1));
    if (type.startsWith('Readonly<') && type.endsWith('>')) return nested(type.slice(9, -1));
    const array = /^(?:Readonly)?Array<([\s\S]+)>$/.exec(type);
    if (array || type.endsWith('[]')) {
      const values = nested((array ? array[1] : type.slice(0, -2)).trim());
      if (!values.length) return [[]];
      const rows = values.slice(0, 16).map(v => [v]);
      // Compare equal, ascending and descending pairs. Singletons cannot
      // expose differences in ordering, indexing and duplicate handling.
      const pairs = [[values[0], values[0]]];
      for (const right of values.slice(1, 5)) {
        pairs.push([values[0], right], [right, values[0]]);
      }
      return [[], ...rows, ...pairs];
    }
    if (!type.startsWith('{') || !type.endsWith('}')) return [];
    const fields = [];
    for (const part of splitType(type.slice(1, -1), ',;\n')) {
      if (!part) continue;
      const match = /^(?:readonly\s+)?([\w$]+)\s*(\?)?\s*:\s*([\s\S]+)$/.exec(part);
      if (!match || fields.length >= 16) return [];
      const values = nested(match[3]);
      if (!values.length && !match[2]) return [];
      if (values.length) fields.push({key: match[1], optional: match[2], values});
    }
    const seed = Object.fromEntries(fields.map(f => [f.key, f.values[0]]));
    const rows = [seed];
    const required = {...seed};
    for (const {key, optional} of fields) {
      if (!optional) continue;
      delete required[key];
      const without = {...seed};
      delete without[key];
      rows.push(without);
    }
    if (fields.some(f => f.optional)) rows.push(required);
    for (let i = 1; i < Math.max(0, ...fields.map(f => f.values.length)); i++) {
      if (fields.length > 1) {
        rows.push(Object.fromEntries(fields.map(f => [f.key, f.values[i % f.values.length]])));
      }
      for (const {key, values} of fields) {
        if (i < values.length) rows.push({...seed, [key]: values[i]});
        if (rows.length >= 64) return rows;
      }
    }
    return rows;
  }
  return samples(annotation);
}
