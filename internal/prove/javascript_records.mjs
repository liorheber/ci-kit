// Generate ordinary JSON arguments, never methods, constructors or evaluated
// expressions. Keep each leaf's literal separate from other guards.
function recordHints(params, js, construct) {
  const positions = new Map();
  params.forEach((param, i) => {
    const name = /^([a-zA-Z_$][\w$]*)\s*(?:=|$)/.exec(param)?.[1];
    if (name) positions.set(name, i + Number(!!construct));
  });
  const code = mask(js.slice(0, 65536));
  const member = /\s*(?:\??\.\s*([a-zA-Z_$][\w$]{0,63})(?![\w$])|(?:\?\.)?\[\s*([0-7])\s*\])/y;
  const call = /\s*\(\s*\)/y;
  const compare = /^\s*(?:[!=]==?|[<>]=?)\s*/;
  const fields = new Map();
  for (const token of code.matchAll(/(?<![\w$.])[a-zA-Z_$][\w$]*/g)) {
    const index = positions.get(token[0]);
    if (index === undefined) continue;
    const path = [];
    let end = token.index + token[0].length, text = false, unsupported = false;
    for (let depth = 0; depth < 8; depth++) {
      member.lastIndex = end;
      const part = member.exec(code);
      if (!part) break;
      const key = part[1] ?? Number(part[2]);
      end = member.lastIndex;
      call.lastIndex = end;
      if (call.test(code)) {
        if (!/^(?:trim(?:Start|End)?|to(?:Lower|Upper)Case)$/.test(key)) {
          unsupported = true;
          break;
        }
        text = true;
        end = call.lastIndex;
      } else {
        if (text || ['prototype', '__proto__', 'constructor', 'length'].includes(key)) {
          unsupported = true;
          break;
        }
        path.push(key);
      }
    }
    if (unsupported || !path.some(key => typeof key === 'string')) continue;
    const op = compare.exec(code.slice(end, end + 128));
    let value;
    if (op) {
      const start = end + op[0].length;
      const match = /^(?:(["'])([^"'\\\r\n]{0,64})\1|(-?\d{1,12}(?:\.\d{1,8})?)|(true|false))(?=$|[\s;,)}&|])/.exec(js.slice(start, start + 80));
      if (match) value = match[1] ? match[2] : match[3] ? Number(match[3]) : match[4] === 'true';
    }
    const id = JSON.stringify([index, path]);
    if (value === undefined && text && !fields.has(id)) value = 'abc';
    if (value === undefined || text && typeof value !== 'string') continue;
    fields.set(id, {index, path, value, text});
    if (fields.size === 12) break;
  }
  return [...fields.values()];
}

function recordExamples(params, js, seed, construct, add) {
  if (typed) return;
  const fields = recordHints(params, js, construct);
  // A plain property with one literal already has a dedicated domain.
  if (!fields.some(f => f.text || f.path.some(k => typeof k === 'number') || f.value !== fields[0].value)) return;
  // Build fresh containers for each input. Reject conflicting paths instead
  // of overwriting a scalar or assigning a named property to an array.
  function emit(selected, replacement) {
    const roots = Object.create(null);
    for (const field of fields) {
      let obj = roots;
      const keys = [String(field.index), ...field.path];
      for (let i = 0; i < keys.length; i++) {
        const key = keys[i];
        if (!obj || typeof obj !== 'object' || Array.isArray(obj) !== (typeof key === 'number')) return;
        const present = Object.hasOwn(obj, key);
        if (i === keys.length - 1) {
          if (present) return;
          obj[key] = field === selected ? replacement : field.value;
        } else {
          if (!present) obj[key] = typeof keys[i + 1] === 'number' ? [] : Object.create(null);
          obj = obj[key];
        }
      }
    }
    if (Buffer.byteLength(JSON.stringify(roots)) <= 4096) add(seed.map((v, i) => roots[i] ?? v));
  }
  emit();
  for (const field of fields.filter(f => typeof f.value === 'number').slice(0, 3)) {
    emit(field, field.value - 1);
    emit(field, field.value + 1);
  }
}
