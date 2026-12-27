// Bounded TypeScript subset. Unknown annotations yield no guesses, preserving
// explicit recordings and test literals. No compiler or project imports here.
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

function findAliases(source) {
  const pattern = /\b(?:interface\s+([\w$]+)\s*(?=\{)|type\s+([\w$]+)\s*=\s*)/g;
  for (const m of mask(source).matchAll(pattern)) {
    const start = m.index + m[0].length;
    const [type] = splitType(source.slice(start, start + 4096), ';\n', true);
    aliases.set(m[1] || m[2], type);
    if (aliases.size >= 256) break;
  }
}

function typedChoices(annotation, nums, strings) {
  let budget = 64;
  function samples(type, depth = 0) {
    if (--budget < 0 || depth > 8 || !type || type.length > 4096) return [];
    const nested = value => samples(value, depth + 1);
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
    if (aliases.has(type)) return nested(aliases.get(type));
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
