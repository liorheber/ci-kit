// A replay constructs its receiver at the first method call, then caches
// it by constructor. It cannot switch between two independent instances of
// the same class or move an initializer past another public call.
const recordTypes = require('node:util').types;
const constructed = new WeakSet();
let pendingReceiver;

// Remember the module's actual method identities before the workload can
// install a spy or replace a prototype function.
function recordedPrototype(target) {
  if (!request.sequence || typeof target !== 'function' ||
      !/^class\b/.test(Function.prototype.toString.call(target))) return;
  const members = new Map();
  for (const key of Object.getOwnPropertyNames(target.prototype).slice(0, 256)) {
    const value = Object.getOwnPropertyDescriptor(target.prototype, key)?.value;
    if (typeof value === 'function') members.set(key, value);
  }
  return members;
}

function receiverState(obj) {
  const values = [], refs = new Set();
  const keys = Reflect.ownKeys(obj);
  if (keys.length > 256) throw Error();
  for (const key of keys) {
    const field = Object.getOwnPropertyDescriptor(obj, key);
    if (typeof key !== 'string' || key.length > 4096 || !field.enumerable || !('value' in field)) throw Error();
    check(field.value, refs);
    values.push([key, field.value]);
  }
  // An argument aliasing a field would be replayed as an independent copy.
  for (const ref of refs) {
    if (identities.size >= 1024) throw Error();
    identities.add(ref);
  }
  const state = JSON.stringify(values);
  if (Buffer.byteLength(state) > 16384) throw Error();
  return state;
}

function constructRecorded(ctor, args, file, name, members) {
  let init;
  try {
    if (pendingReceiver || constructed.has(ctor) || Object.getPrototypeOf(ctor.prototype) !== Object.prototype ||
        (!ctor.length && args.length)) throw Error();
    check(args, identities);
    init = JSON.stringify(args);
    if (Buffer.byteLength(init) > 4096) throw Error();
  } catch {
    skipped++;
    return Reflect.construct(ctor, args);
  }
  let obj;
  nesting++;
  try { obj = Reflect.construct(ctor, args); }
  catch (error) { skipped++; throw error; }
  finally { nesting--; }

  let state;
  try {
    if (recordTypes.isProxy(obj) || Object.getPrototypeOf(obj) !== ctor.prototype) throw Error();
    state = receiverState(obj);
  } catch {
    skipped++;
    return obj;
  }
  constructed.add(ctor);
  pendingReceiver = obj;
  const methods = new Map();
  const receiver = new Proxy(obj, {
    // Methods execute on obj itself. Writes through the facade come from
    // outside the replayable calls, even when JSON looks unchanged.
    set(...args) { skipped++; return Reflect.set(...args); },
    defineProperty(...args) { skipped++; return Reflect.defineProperty(...args); },
    deleteProperty(...args) { skipped++; return Reflect.deleteProperty(...args); },
    setPrototypeOf(...args) { skipped++; return Reflect.setPrototypeOf(...args); },
    get(target, key) {
      const own = Object.getOwnPropertyDescriptor(target, key);
      const member = own ?? Object.getOwnPropertyDescriptor(ctor.prototype, key);
      if (!member || !('value' in member)) {
        if (member || typeof Object.getOwnPropertyDescriptor(Object.prototype, key)?.value === 'function') skipped++;
        return Reflect.get(target, key, target);
      }
      const fn = member.value;
      if (typeof fn !== 'function' || key === 'constructor') return fn;
      if (own || typeof key !== 'string' || !/^[\w$]+$/.test(key) || members.get(key) !== fn ||
          recordTypes.isAsyncFunction(fn) || recordTypes.isGeneratorFunction(fn)) {
        skipped++;
        return fn;
      }
      if (methods.has(key)) return methods.get(key);
      const method = new Proxy(fn, {
        apply(original, self, params) {
          if (self !== receiver) {
            skipped++;
            return Reflect.apply(original, self, params);
          }
          if (nesting) return Reflect.apply(original, obj, params);
          try {
            if (pendingReceiver === obj) pendingReceiver = undefined;
            if (state !== receiverState(obj) || Object.getOwnPropertyDescriptor(ctor.prototype, key)?.value !== original)
              throw Error();
            // Match collect() in javascript.mjs, including static name collisions.
            const construct = ctor.length > 0 || typeof Object.getOwnPropertyDescriptor(ctor, key)?.value === 'function';
            const path = name + (construct ? '.prototype.' : '.') + key;
            capture(file, path, construct ? [JSON.parse(init), ...params] : params);
          } catch { skipped++; }
          nesting++;
          try {
            // Preserve the real receiver for private fields and internal calls.
            const result = Reflect.apply(original, obj, params);
            if (recordTypes.isPromise(result)) skipped++;
            return result === obj ? receiver : result;
          } finally {
            nesting--;
            try { state = receiverState(obj); } catch { skipped++; }
          }
        }
      });
      methods.set(key, method);
      return method;
    }
  });
  return receiver;
}
