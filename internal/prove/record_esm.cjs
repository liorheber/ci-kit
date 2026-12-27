'use strict';

// Route imports of changed ESM sources through one facade per original URL.
// The original runs under its own URL (including import.meta and relative
// imports), in Node's normal cache. No source transformations or extra loads.
function registerESM() {
  const { pathToFileURL } = require('node:url');
  const eligible = new Map();
  for (const [absolute, file] of files) eligible.set(pathToFileURL(absolute).href, file);
  const bySource = new Map(), facades = new Map();
  const bridge = Symbol.for('ci-kit.record.esm');
  globalThis[bridge] = (id, name, value, receiver) => {
    if (typeof value !== 'function' || !request.sequence && /^class\b/.test(Function.prototype.toString.call(value))) return value;
    return wrap(value, facades.get(id).file, name, 0, receiver);
  };
  Module.registerHooks({
    resolve(specifier, context, next) {
      const parent = facades.get(context.parentURL);
      if (parent && specifier === 'ci-kit:original') return {...parent.resolved, shortCircuit:true};
      if (parent && specifier === 'ci-kit:self') return {url:context.parentURL, format:'module', shortCircuit:true};
      const resolved = next(specifier, context);
      const file = eligible.get(resolved.url);
      if (!file || !context.parentURL || !['module', 'module-typescript'].includes(resolved.format) ||
          ![...context.conditions].includes('import')) return resolved;
      if (!bySource.has(resolved.url)) {
        if (facades.size >= 128 || fs.statSync(file).size > 256 * 1024) {
          limited = true;
          return resolved;
        }
        const id = 'ci-kit:record-' + facades.size;
        bySource.set(resolved.url, id);
        facades.set(id, {resolved, file});
      }
      return {url:bySource.get(resolved.url), format:'module', shortCircuit:true};
    },
    load(url, context, next) {
      const facade = facades.get(url);
      if (!facade) return next(url, context);
      let text = fs.readFileSync(facade.file, 'utf8');
      if (facade.resolved.format === 'module-typescript') text = Module.stripTypeScriptTypes(text);
      // Only shadow direct declarations. Let star re-exports preserve live
      // bindings for mutable exports and unrecognized syntax. Only proxy
      // direct class declarations when recording ordered calls.
      const code = text.replace(/\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|\x60(?:\\[\s\S]|[^\x60\\])*\x60/g, ' ');
      const names = new Set();
      for (const match of code.matchAll(/\bexport\s+(?:(default)\b|(?:(?:async\s+)?function\b\s*\*?\s*|const\s+|(class)\s+)([A-Za-z_$][\w$]*)(?![\w$]))/g)) {
        if (names.size >= 256) { limited = true; break; }
        if (!match[2] || request.sequence) names.add(match[1] || match[3]);
      }
      let source = "import * as real from 'ci-kit:original'; import * as self from 'ci-kit:self'; export * from 'ci-kit:original';\n";
      // Star exports exclude default. Forward unsupported default bindings
      // unchanged (for example, a mutable alias or a declaration over budget).
      if (!names.has('default') && /\bexport\s+(?:default\b|\{[^}]*\bdefault\s*[,}])/.test(code))
        source += "export {default} from 'ci-kit:original';\n";
      // Source paths and repository expressions never enter the generated
      // module. Export names are quoted strings, local names are counters.
      let i = 0;
      for (const name of names) {
        const key = JSON.stringify(name);
        source += `const f${i} = globalThis[Symbol.for('ci-kit.record.esm')](import.meta.url,${key},real[${key}],self); export {f${i} as ${key}};\n`;
        i++;
      }
      return {format:'module', source, shortCircuit:true};
    }
  });
}
