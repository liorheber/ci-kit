// Search only within the edited module's package. Follow static relative
// imports and re-exports as *hints*. The hints never grant coverage.
function packageRoot(local) {
  for (let dir = path.dirname(local); dir.startsWith(here + path.sep); dir = path.dirname(dir)) {
    if (fs.existsSync(path.join(dir, 'package.json'))) return dir;
  }
  return here;
}

function productionFile(local, root) {
  if (!local.startsWith(root + path.sep) || !/\.[cm]?js$/.test(local)) return false;
  const name = path.relative(root, local).split(path.sep).join('/');
  if (/(?:^|\/)(?:\.|node_modules\/|__\w+__\/|(?:fixtures?|examples?|benchmarks?|scripts?|bin)\/)|(?:^|[./_-])(?:tests?|specs?)(?:[./_-]|$)/i.test(name)) return false;
  const stat = fs.statSync(local, {throwIfNoEntry:false});
  return stat?.isFile() && stat.size <= 256000 && fs.realpathSync(local) === local && packageRoot(local) === root;
}

function resolveLocal(root, from, specifier) {
  const base = path.resolve(from, specifier);
  if (!base.startsWith(root + path.sep)) return;
  if (path.extname(base)) return productionFile(base, root) ? base : undefined;
  const matches = [base+'.js', base+'.mjs', path.join(base,'index.js')].filter(p => productionFile(p,root));
  if (matches.length === 1) return matches[0];
}

function dependencies(local, source, root) {
  const code = mask(source);
  const edges = new Map();
  let remaining = 128;
  const refs = /(?<![\w$.])(?:from\s*|import\s*|require\s*\(\s*)(["'])(\.{1,2}\/[^'"\\\n?#]{1,512})\1/g;
  for (const m of source.matchAll(refs)) {
    if (code[m.index] !== source[m.index]) continue;
    if (m[0].startsWith('require') && !/^\s*\)/.test(code.slice(m.index + m[0].length))) continue;
    if (--remaining < 0) break;
    const target = resolveLocal(root, path.dirname(local), m[2]);
    if (target) {
      if (!edges.has(target)) edges.set(target, []);
      edges.get(target).push(m.index);
    }
  }
  return edges;
}

function publicRoutes() {
  const root = packageRoot(file);
  if (!productionFile(file, root)) return [];
  const entries = new Set();
  function add(name) {
    if (typeof name !== 'string' || /[?#*\\]/.test(name) || path.isAbsolute(name) || entries.size >= 16) return;
    const p = resolveLocal(root, root, name);
    if (p && p !== file) entries.add(p);
  }
  const manifest = path.join(root,'package.json');
  if (fs.existsSync(manifest)) {
    const stat = fs.lstatSync(manifest);
    if (!stat.isFile() || stat.size > 256000) return [];
    const pkg = JSON.parse(fs.readFileSync(manifest,'utf8'));
    function visit(v, depth) {
      if (typeof v === 'string') add(v);
      else if (v && typeof v === 'object' && depth < 4) {
        for (const [key, value] of Object.entries(v).slice(0, 32)) {
          if (key.startsWith('.') || ['import','require','node','default'].includes(key)) visit(value,depth+1);
        }
      }
    }
    if (pkg.exports) visit(pkg.exports,0);
    else { add(pkg.main); add(pkg.module); }
  }
  if (!entries.size) for (const ext of ['js','mjs','cjs']) add('index.' + ext);
  const graph = new Map();
  let budget = 4 << 20;
  function edges(p) {
    if (!graph.has(p)) {
      if (graph.size >= 128 || (budget -= fs.statSync(p).size) < 0) return new Map();
      graph.set(p, dependencies(p, fs.readFileSync(p,'utf8'), root));
    }
    return graph.get(p);
  }
  const routes = [];
  const relative = p => path.relative(here, p).split(path.sep).join('/');
  for (const entry of entries) {
    const seen = new Set([entry]), queue = [[entry]];
    for (const route of queue) {
      const deps = edges(route.at(-1));
      if (deps.has(file)) {
        routes.push([...route,file].map(relative));
        break;
      }
      if (route.length < 6) for (const dep of deps.keys()) {
        if (seen.has(dep) || seen.size >= 128) continue;
        seen.add(dep);
        queue.push([...route,dep]);
      }
    }
    if (routes.length === 3) return routes;
  }
  if (routes.length) return routes;
  // A side-effect import can install a method on an exported constructor
  // without assigning a local name. Prefer a direct sibling in this case.
  const dir = path.dirname(file);
  for (const entry of fs.readdirSync(dir,{withFileTypes:true}).slice(0,256)) {
    if (!entry.isFile()) continue;
    const p = path.join(dir,entry.name);
    if (p !== file && productionFile(p,root) && edges(p).has(file)) routes.push([p,file].map(relative));
    if (routes.length === 3) break;
  }
  return routes;
}

// Match actual exported functions to their source, including functions
// installed by a side-effect import and private helpers inside a factory.
function linkedTargets(route) {
  const root = packageRoot(file);
  const sources = [];
  const paths = route.map(p=>path.resolve(here,p));
  let boundary;
  for (const [i, local] of paths.entries()) {
    if (!productionFile(local, root)) return [];
    const source = fs.readFileSync(local,'utf8');
    const next = paths[i+1];
    const hits = [];
    if (next) {
      const offsets = dependencies(local,source,root).get(next);
      if (!offsets) return [];
      for (const offset of offsets) hits.push([offset,offset+1]);
      const bindings = new Set();
      for (const m of source.matchAll(imports)) {
        if (!offsets.some(n => m.index <= n && n < m.index + m[0].length)) continue;
        const binding = m[1] || m[2];
        for (const part of binding.replace(/[{}]/g,'').split(',')) {
          bindings.add(part.trim().split(/\s+as\s+|\s*:\s*/).at(-1));
        }
      }
      for (const m of mask(source).matchAll(/(?<![\w$.])[\w$]+/g)) {
        if (bindings.has(m[0])) hits.push([m.index,m.index+m[0].length]);
      }
    } else {
      const lines = source.split('\n');
      const edited = new Set(request.lines);
      let offset = 0;
      for (const [j,line] of lines.entries()) {
        if (edited.has(j+1)) hits.push([offset,offset+line.length]);
        offset += line.length+1;
      }
      boundary = request.lines.map(n=>lines[n-1]).join('\n').slice(0,4096);
    }
    // Both import references and edited lines are disjoint within a file.
    // Search by offset since large declarations can contain many references.
    hits.sort((a,b) => a[0]-b[0]);
    function edited(start,end) {
      let lo = 0, hi = hits.length;
      while (lo < hi) {
        const mid = (lo+hi) >> 1;
        if (hits[mid][1] <= start) lo = mid+1;
        else hi = mid;
      }
      return lo < hits.length && hits[lo][0] < end;
    }
    const {relatedTo} = changedHelpers(source,edited,true);
    sources.push({source,edited,relatedTo});
  }
  const targets = [];
  for (const [name, entry] of functions) {
    const code = Function.prototype.toString.call(entry.fn);
    if (code.length > 65536 || code.includes('[native code]')) continue;
    for (const {source,edited,relatedTo} of sources) {
      const pos = source.indexOf(code);
      if (pos < 0 || source.lastIndexOf(code) !== pos) continue;
      const related = relatedTo(code);
      if (!related && !edited(pos,pos+code.length)) continue;
      const scope = entry.instance ? Function.prototype.toString.call(entry.owner) : '';
      const calls = inputs(name,code,code,entry,boundary+'\n'+related.slice(0,16384),scope);
      if (calls.length) targets.push({name,indirect:true,inputs:calls.slice(0,64)});
      break;
    }
    if (targets.length >= 4) break;
  }
  return targets;
}
