// The npm package exports its one function as `module.exports` (a CommonJS default export).
// go-anything's JS wrapper names its binding after the export, and a binding called `default`
// is not a valid JavaScript identifier, so the port is bridged from this one-line adapter,
// which exposes the same function under a name. `ms` here is the package's default export,
// unchanged: nothing else is wrapped, reordered or copied.
module.exports = { ms: require("./index.js") };
