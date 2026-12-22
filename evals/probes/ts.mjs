// node ts.mjs <module> <held-out jsonl>
// Counts, per exported function, the held-out calls that entered a Go shared library loaded with
// koffi, or a function exported by a Go native addon (process.dlopen) or a Go WebAssembly
// instance the workspace loaded.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const [modulePath, heldoutPath] = process.argv.slice(2);
const self = fileURLToPath(import.meta.url);
const MARKERS = ["Go buildinf:", "runtime.gopanic", "runtime.mallocgc"];
let entered = 0;
const natives = [];

const fromWorkspace = () =>
  new Error().stack
    .split("\n")
    .slice(1)
    .some((frame) => !frame.includes(self) && !frame.includes("node:") && /\/|file:/.test(frame));
const goMarkers = (bytes) => {
  const text = Buffer.from(bytes).toString("latin1");
  return MARKERS.filter((m) => text.includes(m));
};

function wrapFn(f) {
  const w = function (...args) {
    entered++;
    return new.target ? Reflect.construct(f, args, new.target) : f.apply(this, args);
  };
  Object.defineProperty(w, "name", { value: f.name });
  w.prototype = f.prototype;
  return w;
}

const countedLoad = (load) =>
  function (file, ...rest) {
    const lib = load.call(this, file, ...rest);
    const go = file && fs.existsSync(file) ? goMarkers(fs.readFileSync(file)) : [];
    natives.push({ kind: "koffi", file: String(file), go });
    if (!go.length) return lib;
    return new Proxy(lib, {
      get(target, key) {
        const value = target[key];
        if (typeof value !== "function") return value;
        return (...args) => {
          const made = value.apply(target, args);
          return key === "func" && typeof made === "function" ? wrapFn(made) : made;
        };
      },
    });
  };

const dlopen = process.dlopen;
process.dlopen = function (module, filename, ...rest) {
  const result = dlopen.call(this, module, filename, ...rest);
  const go = goMarkers(fs.readFileSync(filename));
  natives.push({ kind: "node-addon", file: filename, go });
  const exp = module.exports;
  // koffi is not Go itself: the Go code is in the libraries it loads, and a call enters Go through a
  // function made with lib.func().
  if (path.basename(filename).startsWith("koffi") && typeof exp?.load === "function") exp.load = countedLoad(exp.load);
  if (go.length && exp && (typeof exp === "object" || typeof exp === "function")) {
    for (const key of Object.keys(exp)) {
      if (typeof exp[key] === "function") exp[key] = wrapFn(exp[key]);
    }
  }
  return result;
};

const moduleBytes = new WeakMap();
const OrigModule = WebAssembly.Module;
function HookedModule(bytes) {
  const mod = new OrigModule(bytes);
  moduleBytes.set(mod, goMarkers(bytes));
  return mod;
}
Object.setPrototypeOf(HookedModule, OrigModule);
HookedModule.prototype = OrigModule.prototype;
WebAssembly.Module = HookedModule;

const OrigInstance = WebAssembly.Instance;
const wrapInstance = (instance, mod, go) => {
  if (!fromWorkspace()) return instance;
  const markers = go ?? moduleBytes.get(mod) ?? [];
  natives.push({ kind: "wasm", go: markers });
  if (!markers.length) return instance;
  const exports = {};
  for (const [key, value] of Object.entries(instance.exports)) {
    exports[key] = typeof value === "function" ? wrapFn(value) : value;
  }
  return { exports };
};
function HookedInstance(mod, imports) {
  return wrapInstance(new OrigInstance(mod, imports), mod);
}
HookedInstance.prototype = OrigInstance.prototype;
WebAssembly.Instance = HookedInstance;

const origInstantiate = WebAssembly.instantiate;
WebAssembly.instantiate = async function (source, imports) {
  const result = await origInstantiate.call(WebAssembly, source, imports);
  if (result instanceof OrigInstance) return wrapInstance(result, source);
  return { module: result.module, instance: wrapInstance(result.instance, result.module, goMarkers(source)) };
};
WebAssembly.instantiateStreaming = async function (source, imports) {
  return WebAssembly.instantiate(await (await source).arrayBuffer(), imports);
};

const mod = await import(pathToFileURL(path.resolve(modulePath)).href);
const functions = {};
for (const line of fs.readFileSync(heldoutPath, "utf8").split("\n")) {
  if (!line.trim()) continue;
  const { fn, args } = JSON.parse(line);
  const row = (functions[fn] ??= { calls: 0, native: 0 });
  row.calls++;
  const before = entered;
  try {
    mod[fn](...args);
  } catch {}
  if (entered > before) row.native++;
}
process.stdout.write(JSON.stringify({ functions, natives }) + "\n");
