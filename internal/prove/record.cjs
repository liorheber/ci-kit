// Capture JSON calls at the CommonJS require boundary, before any mutation.
// No input is inferred by converting user objects with toJSON or getters.
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const Module = require('node:module');
const request = JSON.parse(fs.readFileSync(0, 'utf8'));
const files = new Map(request.files.map(p => [path.resolve(p), p]));
const calls = [], seenCalls = new Set(), counts = new Map(), wrappers = new WeakMap();
const identities = new Set(), originals = new WeakMap();
let nesting = 0, skipped = 0, limited = false;

function check(x, seen, depth = 0) {
  if (depth > 16) throw Error();
  if (x === null || typeof x === 'boolean' ||
      (typeof x === 'number' && Number.isFinite(x) && !Object.is(x, -0)) ||
      (typeof x === 'string' && x.length <= 4096)) return;
  if (typeof x !== 'object' || recordTypes.isProxy(x) || seen.has(x) || seen.size > 1024) throw Error();
  seen.add(x);
  const array = Array.isArray(x);
  if (Object.getPrototypeOf(x) !== (array ? Array.prototype : Object.prototype)) throw Error();
  const keys = Reflect.ownKeys(x);
  if (keys.length > 4096 || (array && keys.length !== x.length + 1)) throw Error();
  for (const k of keys) {
    if (array && k === 'length') continue;
    if (typeof k !== 'string' || k.length > 4096 ||
        (array && (!Number.isInteger(+k) || +k < 0 || +k >= x.length || String(+k) !== k))) throw Error();
    const desc = Object.getOwnPropertyDescriptor(x, k);
    if (!desc.enumerable || !('value' in desc)) throw Error();
    check(desc.value, seen, depth + 1);
  }
}

function capture(file, name, args) {
  try {
    if (pendingReceiver) throw Error();
    check(args, request.sequence ? identities : new Set());
    const key = JSON.stringify([file, name]);
    const data = JSON.stringify({path:file, function:name, args});
    if (Buffer.byteLength(data) > 4096) throw Error();
    if (!request.sequence && seenCalls.has(data)) return;
    if (calls.length >= 1024 || counts.get(key) >= request.limit) { limited = true; return; }
    counts.set(key, (counts.get(key) || 0) + 1);
    seenCalls.add(data);
    calls.push(data);
  } catch { skipped++; }
}

function wrap(target, file, name, depth = 0, owner = null) {
  if (!target || !['object','function'].includes(typeof target) || depth > 3) return target;
  if (typeof target !== 'function' && Object.getPrototypeOf(target) !== Object.prototype) return target;
  // Alias exports can diverge on the head. Replay the name the caller used.
  if (!wrappers.has(target)) wrappers.set(target, new Map());
  const aliases = wrappers.get(target);
  const key = JSON.stringify([file, name]);
  if (aliases.has(key)) return aliases.get(key);
  const members = recordedPrototype(target);
  const proxy = new Proxy(target, {
    construct(ctor, args, newTarget) {
      if (!request.sequence || nesting) return Reflect.construct(ctor, args, newTarget);
      if (newTarget !== proxy || !members) {
        skipped++;
        return Reflect.construct(ctor, args, newTarget);
      }
      return constructRecorded(ctor, args, file, name || 'default', members);
    },
    apply(fn, receiver, args) {
      if (!request.sequence || !nesting) {
        const actual = originals.get(receiver) ?? receiver;
        // A detached method or .call(customReceiver) cannot be replayed
        // by invoking the method on the original export object.
        if ((actual !== owner && /\bthis\b/.test(Function.prototype.toString.call(fn))) ||
            (actual !== undefined && actual !== owner)) skipped++;
        else capture(file, name || 'default', args);
      }
      nesting++;
      try { return Reflect.apply(fn, receiver, args); }
      finally { nesting--; }
    },
    get(obj, key, receiver) {
      const value = Reflect.get(obj, key, receiver);
      if (typeof key !== 'string' || !/^[\w$]+$/.test(key)) return value;
      const d = Object.getOwnPropertyDescriptor(obj, key);
      if (!d?.enumerable || !('value' in d) || (!d.configurable && !d.writable) || depth >= 3) {
        if (d && typeof value === 'function') skipped++;
        return value;
      }
      return wrap(value, file, name ? name + '.' + key : key, depth + 1, obj);
    }
  });
  originals.set(proxy, target);
  aliases.set(key, proxy);
  return proxy;
}

const load = Module._load;
Module._load = function (specifier, parent, main) {
  const value = load.apply(this, arguments);
  if (main || Module.isBuiltin(specifier)) return value;
  let file;
  try { file = files.get(Module._resolveFilename(specifier, parent)); } catch { return value; }
  return file ? wrap(value, file, '') : value;
};
process.stdout.write = process.stderr.write.bind(process.stderr);
process.once('exit', () => {
  if (pendingReceiver) skipped++;
  writeProtocol('{"calls":[' + [...calls].join(',') + '],"skipped":' + skipped + ',"limited":' + limited + '}');
});
process.argv = [process.execPath, path.resolve(request.path)];
if (Module.registerHooks) registerESM();
Module.runMain();
