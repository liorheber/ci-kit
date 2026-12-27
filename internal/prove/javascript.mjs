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
// Retry extensionless imports only after native resolution fails. Keep
// package subpaths under Node’s own exports and resolution rules.
if (request.resolveJS) {
  if (typeof nodeModule.register !== 'function')
    throw new SyntaxError('--resolve-js requires Node with module.register');
  async function resolve(specifier, context, next) {
    try { return await next(specifier, context); }
    catch (err) {
      if (!['ERR_MODULE_NOT_FOUND', 'ERR_UNSUPPORTED_DIR_IMPORT'].includes(err.code) ||
          !context.parentURL?.startsWith('file:') || /[?#\\]/.test(specifier)) throw err;
      const root = process.cwd() + path.sep;
      if (!fileURLToPath(context.parentURL).startsWith(root)) throw err;
      if (!/^\.{1,2}\//.test(specifier)) {
        // Never resolve a package by inspecting files in node_modules.
        // Preserve all exports restrictions and leave bare roots alone.
        if (err.code !== 'ERR_MODULE_NOT_FOUND' || path.extname(specifier) ||
            !/^(?:@[\w-][\w.-]*\/)?[\w-][\w.-]*(?:\/[\w-][\w.-]*)+$/.test(specifier)) throw err;
        return next(specifier + '.js', context);
      }
      const base = fileURLToPath(new URL(specifier, context.parentURL));
      if (path.extname(base) || !base.startsWith(root)) throw err;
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
let transformedTarget;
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
        const matches = candidates.filter(p => fs.statSync(p, {throwIfNoEntry:false})?.isFile());
        if (matches.length !== 1 || !fs.realpathSync(matches[0]).startsWith(here + path.sep)) throw err;
        return next(pathToFileURL(matches[0]).href, context);
      }
    },
    load(url, context, next) {
      if (!url.startsWith('file:') || !/\.[cm]?ts$/.test(url)) return next(url, context);
      const local = fileURLToPath(url);
      if (!local.startsWith(here + path.sep) || local.includes(path.sep + 'node_modules' + path.sep) ||
          !fs.realpathSync(local).startsWith(here + path.sep) || fs.statSync(local).size > 256_000)
        return next(url, context);
      let result;
      try { result = next(url, context); }
      catch (err) {
        // Node may try type erasure inside next() for an ambiguous .ts extension.
        if (err.code !== 'ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX') throw err;
        result = {source:fs.readFileSync(local), format:context.format};
      }
      if (!result.source) return result;
      const source = Buffer.from(result.source).toString('utf8');
      let stripped;
      try { stripped = nodeModule.stripTypeScriptTypes(source); }
      catch (err) {
        if (err.code !== 'ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX') throw err;
        const map = local === file && !request.name;
        const transformed = nodeModule.stripTypeScriptTypes(source, {mode:'transform', sourceMap:map, sourceUrl:url});
        const js = eraseTypeBindings(transformed, source, local);
        let format = result.format?.replace('-typescript', '');
        if (!format && /^\s*(?:import|export)\s/m.test(mask(js))) format = 'module';
        if (format !== 'module' && format !== 'commonjs') throw err;
        if (map) transformedTarget = {source, js};
        return {format, source:js, shortCircuit:true};
      }
      if (stripped === source) return result;
      const js = eraseTypeBindings(stripped, source, local, true);
      if (js !== stripped && result.format?.startsWith('module'))
        return {format:'module', source:js, shortCircuit:true};
      return result;
    }
  });
}
const namespace = await import(pathToFileURL(file).href);
const functions = new Map();
let inspected = 0;
// An exported instance is already constructed. Keep it as the receiver,
// including private fields and constructor arguments chosen by the module.
// Inspect only own fields and its immediate user-defined prototype. A data
// property or accessor on the instance shadows the corresponding method.
function collectSingleton(receiver, name) {
  const proto = Object.getPrototypeOf(receiver);
  if (!proto || proto === Object.prototype) return;
  const ctor = Object.getOwnPropertyDescriptor(proto, 'constructor')?.value;
  if (ctor && (typeof ctor !== 'function' ||
      Object.getOwnPropertyDescriptor(ctor, 'prototype')?.value !== proto ||
      Function.prototype.toString.call(ctor).includes('[native code]'))) return;
  const prefix = name === 'default' ? '' : name + '.';
  for (const owner of [receiver, proto]) {
    for (const key of Object.getOwnPropertyNames(owner).slice(0, 256)) {
      if (++inspected > 4096) return;
      if (key === 'constructor' || !/^[\w$]+$/.test(key) ||
          (owner === proto && Object.hasOwn(receiver, key))) continue;
      const fn = Object.getOwnPropertyDescriptor(owner,key)?.value;
      if (typeof fn !== 'function' || /^(?:class\b)|\[native code\]/.test(Function.prototype.toString.call(fn))) continue;
      const target = prefix + key;
      if (!functions.has(target)) functions.set(target, {fn, owner:receiver, singleton:true, ctor});
    }
  }
}

function collect(owner, key, name = key, ancestors = [], parent) {
  if (++inspected > 4096) return;
  const fn = Object.getOwnPropertyDescriptor(owner, key)?.value;
  if (!fn || key === 'module.exports' || ancestors.includes(fn)) return;
  if (typeof fn !== 'function' || !/^class\b/.test(Function.prototype.toString.call(fn))) {
    if (typeof fn === 'function') {
      // Some factories expose their products' prototype as a property.
      // Remember the direct parent. No method path comes from an input.
      const factory = parent?.prototype === owner ? {...parent, member:key} : undefined;
      functions.set(name, { fn, owner, factory });
      // Pre-class constructors attach methods to their own prototype,
      // sometimes through a local alias. Do not call accessors or walk
      // inherited prototypes while enumerating them.
      const proto = Object.getOwnPropertyDescriptor(fn, 'prototype')?.value;
      if (proto && typeof proto === 'object' && /^function\s/.test(Function.prototype.toString.call(fn))) {
        for (const member of Object.getOwnPropertyNames(proto).slice(0, 256)) {
          if (++inspected > 4096) return;
          if (member === 'constructor' || !/^[\w$]+$/.test(member)) continue;
          const method = Object.getOwnPropertyDescriptor(proto, member)?.value;
          if (typeof method === 'function') functions.set(name + '.prototype.' + member,
            { fn:method, owner:fn, instance:true, construct:true, prototypeMethod:true });
        }
      }
    }
    if (typeof fn === 'object' && ancestors.length < 3) collectSingleton(fn, name);
    // Libraries can attach utilities to their primary callable, or group
    // functions into nested namespaces. Do not invoke getters to find them.
    if (ancestors.length < 3 && (typeof fn === 'function' ||
        (typeof fn === 'object' && [Object.prototype, null].includes(Object.getPrototypeOf(fn))))) {
      for (const member of Object.keys(fn).slice(0, 256)) {
        if (!/^[\w$]+$/.test(member)) continue;
        const prefix = name === 'default' ? '' : name + '.';
        const next = typeof fn === 'function' ? {fn, owner}
          : parent && !parent.prototype ? {...parent, prototype:fn} : undefined;
        collect(fn, member, prefix + member, [...ancestors, fn], next);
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

// Only typed inputs opt into descriptors. No source or method
// names come from the descriptor. A literal escapes its entire subtree.
const callbacks = new WeakMap();
function hydrate(value, methods, owner, key) {
  if (!value || typeof value !== 'object') return value;
  const keys = Object.keys(value);
  if (Object.hasOwn(value, '$queue') || Object.hasOwn(value, '$factory')) throw Error();
  if (Object.hasOwn(value, '$literal') || Object.hasOwn(value, '$callback')) {
    if (keys.length !== 1) throw Error();
    if (keys[0] === '$literal') return value.$literal;
    if (value.$callback !== 'args') throw Error();
    const fn = { callback(...args) {
      return { args, receiver: owner && this === owner ? 'owner' : null };
    } }.callback;
    callbacks.set(fn, 'args');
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
  if (callbacks.has(value) && Reflect.ownKeys(value).length === 2) return tag('callback', callbacks.get(value));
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

// A fluent method or factory may expose state through a public JSON
// representation. Use the actual serialization hook once on a returned
// instance. Never read class fields or invoke a getter to find the hook.
function normalizeReturn(value) {
  if (value && typeof value === 'object') {
    const proto = Object.getPrototypeOf(value);
    if (proto && proto !== Object.prototype && !Array.isArray(value) &&
        !(value instanceof Date) && !Buffer.isBuffer(value)) {
      const hook = Object.getOwnPropertyDescriptor(value, 'toJSON') ??
        Object.getOwnPropertyDescriptor(proto, 'toJSON');
      if (typeof hook?.value === 'function') {
        const result = Reflect.apply(hook.value, value, ['']);
        return tag('toJSON', normalize(result, new Set([value])));
      }
      // Only accept an explicit primitive projection. A default
      // "[object Object]" would hide every difference in an opaque object.
      if (!hook && !(value instanceof Map || value instanceof Set ||
          value instanceof RegExp || ArrayBuffer.isView(value))) {
        const projection = Object.getOwnPropertyDescriptor(value, 'valueOf') ??
          Object.getOwnPropertyDescriptor(proto, 'valueOf');
        if (typeof projection?.value === 'function') {
          const primitive = Reflect.apply(projection.value, value, []);
          if (['number','bigint','boolean','string'].includes(typeof primitive))
            return tag('valueOf', normalize(primitive));
        }
      }
    }
  }
  return normalize(value);
}

// Copy argument data at invocation time, before the caller can mutate it.
// Reject accessors, custom instances, sparse arrays and large or cyclic graphs.
function snapshotEvent(event) {
  const values = [event];
  for (const v of values) {
    if (!v || typeof v !== 'object') continue;
    const array = Array.isArray(v), proto = Object.getPrototypeOf(v);
    if (array ? proto !== Array.prototype || v.length > 128 : ![null, Object.prototype].includes(proto))
      throw Error();
    const keys = Reflect.ownKeys(v);
    if (array && keys.length !== v.length + 1) throw Error();
    for (const key of keys) {
      if (array && key === 'length') continue;
      if (typeof key !== 'string' || array && !/^(0|[1-9]\d*)$/.test(key)) throw Error();
      const field = Object.getOwnPropertyDescriptor(v, key);
      if (!field?.enumerable || !('value' in field) || values.length >= 128) throw Error();
      values.push(field.value);
    }
  }
  return normalize(event);
}

// Observe calls completed by the time the outer return or promise settles.
// A failed snapshot must never throw into project code or yield a partial trace.
function observeCallbacks(args) {
  const log = {events:[], invalid:false};
  for (const [index, arg] of args.entries()) {
    if (arg?.$callback !== 'trace' || Array.isArray(arg)) continue;
    if (Object.keys(arg).length !== 1) throw Error();
    const fn = { callback(...values) {
      if (log.invalid) return;
      try {
        if (log.events.length === 64) throw Error();
        log.events.push({index, args:snapshotEvent(values)});
        if (JSON.stringify(log.events).length > 8192) throw Error();
      } catch { log.invalid = true; }
    } }.callback;
    callbacks.set(fn, 'trace');
    args[index] = fn;
    log.active = true;
  }
  return log.active ? log : undefined;
}

// Capture the public callback protocol, never the queue's internal
// fields. Bound both task count and callbacks. A partial trace, a getter
// in place of push, or a job that never completes is not evidence.
function observeQueue(fn, owner, args) {
  const [descriptor, ...limits] = args;
  const items = descriptor.$queue;
  const priority = Object.hasOwn(descriptor, 'priorities');
  const priorities = descriptor.priorities;
  if (Object.keys(descriptor).length !== (priority ? 2 : 1) || !Array.isArray(items) ||
      (priority && (!Array.isArray(priorities) || priorities.length !== items.length ||
        !priorities.every(Number.isSafeInteger))) ||
      !items.length || items.length > 8 || !items.every(Number.isSafeInteger) ||
      limits.length > 2 || !limits.every(n => Number.isInteger(n) && n > 0 && n <= 8))
    return {kind:'invalid_fixture'};

  return new Promise(resolve => {
    const trace = [], completed = new Set();
    let closed = false, pending = 0, workers = 0;
    const timer = setTimeout(fail, 150);
    function finish(result) {
      closed = true;
      clearTimeout(timer);
      resolve(result);
    }
    function fail() { finish({kind:'unsupported'}); }
    function record(event) {
      try {
        // Limit the graph before normalizing it. Never read a project
        // getter or walk an unbounded/cyclic callback result.
        trace.push(snapshotEvent(event));
        if (JSON.stringify(trace).length > 8192) fail();
      } catch { fail(); }
    }
    function worker(value, done) {
      if (closed || typeof done !== 'function' || ++workers > 16) return fail();
      record(['worker', value]);
      pending++;
      queueMicrotask(() => {
        if (closed) return;
        pending--;
        try {
          const result = done(null, value);
          if (result instanceof Promise) result.catch(fail);
        } catch { fail(); }
      });
    }
    function complete(index, results) {
      if (closed || workers === pending || completed.has(index) || results.length > 8) return fail();
      completed.add(index);
      try {
        if (results[0] instanceof Error) {
          const error = results[0];
          const name = Object.getOwnPropertyDescriptor(error, 'name') ??
            Object.getOwnPropertyDescriptor(Object.getPrototypeOf(error), 'name');
          if (typeof name?.value !== 'string') return fail();
          record(['error', index, name.value, results.slice(1)]);
        } else record(['complete', index, results]);
      } catch { return fail(); }
      if (completed.size !== items.length) return;
      // Drain the current turn so a duplicate or premature completion is
      // not mistaken for a fully observed call.
      setImmediate(() => {
        if (!closed && !pending) finish({kind:'return', value:tag('queue', trace)});
        else fail();
      });
    }
    try {
      const queue = Reflect.apply(fn, owner, [worker, ...limits]);
      if (queue instanceof Promise) { queue.catch(fail); return fail(); }
      if (!queue || typeof queue !== 'object' || Array.isArray(queue) || Object.isFrozen(queue)) return fail();
      const push = Object.getOwnPropertyDescriptor(queue, 'push')?.value;
      if (typeof push !== 'function') return fail();
      for (const [index, item] of items.entries()) {
        if (closed) break;
        const callback = (...results) => complete(index, results);
        const values = priority ? [item, priorities[index], callback] : [item, callback];
        const result = Reflect.apply(push, queue, values);
        if (result instanceof Promise) result.catch(fail);
      }
    } catch { fail(); }
  });
}

async function observe({ fn, owner, instance, construct, factory }, input, session, trace) {
  if (Object.keys(input.kwargs ?? {}).length) return { kind: 'unsupported' };
  const args = input.args ?? [];
  const steps = input.then ?? [];
  const methods = new Map(), observed = new Map();
  let initFactory, callbackLog;
  if (input.typed) {
    if (args[0] && Object.hasOwn(args[0], '$queue')) {
      if (typed || instance || construct || steps.length || session) return {kind:'invalid_fixture'};
      return observeQueue(fn, owner, args);
    }
    if (args[0] && Object.hasOwn(args[0], '$factory')) {
      initFactory = args[0].$factory;
      if (!factory || construct || steps.length || session || Object.keys(args[0]).length !== 1 ||
          !Array.isArray(initFactory) || initFactory.length > 12) return {kind:'invalid_fixture'};
      args[0] = initFactory;
    }
    try {
      callbackLog = observeCallbacks(args);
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
  if (initFactory) {
    try {
      const receiver = await Reflect.apply(factory.fn, factory.owner, initFactory);
      if (!receiver || typeof receiver !== 'object' || Object.getPrototypeOf(receiver) !== owner ||
          Object.hasOwn(receiver, factory.member) || Object.getOwnPropertyDescriptor(owner, factory.member)?.value !== fn)
        return {kind:'unsupported'};
      owner = receiver;
    } catch {
      return {kind:'unsupported'};
    }
  }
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
    const values = construct || initFactory ? args.slice(1) : args;
    value = await (trace ? trace.invoke(fn, owner, values) : Reflect.apply(fn, owner, values));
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
    const result = { kind, value: iterable ? tag('iterable', normalize(value)) : normalizeReturn(value) };
    try {
      const after = state();
      if (JSON.stringify(after) !== before) result.after = after;
    } catch {
      if (!input.typed) throw Error();
      result.opaque = true;
    }
    if (callbackLog) {
      if (callbackLog.invalid || (!callbackLog.events.length && value === undefined)) return {kind:'unsupported'};
      result.after ??= {};
      result.after.callbacks = callbackLog.events;
    }
    if (initFactory && value !== owner) {
      result.after ??= {};
      result.after.receiver = normalizeReturn(owner);
    }
    if (JSON.stringify(result).length <= 16_384) return result;
  } catch {
    // A cycle or an unsupported result is not evidence of a behavior change.
  }
  return { kind: 'unsupported' };
}
