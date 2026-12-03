package ts

// Hooks that the routes concern needs from other concerns. Each is a plain copy or no-op of what
// its owner ports; the integrator replaces them with the owner's (and deletes this file).
//
//   - routesNodeBuiltins, routesKnownInert: `NODE_BUILTINS` and `KNOWN_INERT` of ts/packages.rs
//     (owner: packages.go).
//   - routes.go has `trackOrigin`, which cli.rs `track_declarator` calls (owner: cli.go). It needs
//     no call from cli.go: mountVar (mounts side of the same visit) calls it, and it is idempotent.

var routesNodeBuiltins = map[string]bool{}

var routesKnownInert = map[string]bool{}

func init() {
	for _, p := range []string{
		"assert", "async_hooks", "buffer", "child_process", "cluster", "console", "constants",
		"crypto", "dgram", "diagnostics_channel", "dns", "domain", "events", "fs", "http", "http2",
		"https", "inspector", "module", "net", "os", "path", "perf_hooks", "process", "punycode",
		"querystring", "readline", "repl", "stream", "string_decoder", "sys", "timers", "tls",
		"trace_events", "tty", "url", "util", "v8", "vm", "wasi", "worker_threads", "zlib",
	} {
		routesNodeBuiltins[p] = true
	}
	for _, p := range []string{
		"@chakra-ui/react", "@emotion/css", "@emotion/react", "@emotion/styled", "@headlessui/react",
		"@heroicons/react", "@hookform/resolvers", "@mui/icons-material", "@mui/material",
		"@react-three/fiber", "@reduxjs/toolkit", "@tanstack/react-query", "@tanstack/react-table",
		"antd", "chart.js", "class-variance-authority", "classnames", "clsx", "d3", "formik",
		"framer-motion", "i18next", "immer", "jotai", "lit", "lucide-react", "mobx",
		"mobx-react-lite", "preact", "react", "react-chartjs-2", "react-dom", "react-dropzone",
		"react-hook-form", "react-hot-toast", "react-i18next", "react-icons", "react-markdown",
		"react-redux", "react-select", "react-toastify", "recharts", "recoil", "redux", "solid-js",
		"sonner", "svelte", "swr", "tailwind-merge", "three", "vue", "zustand",
		"@paralleldrive/cuid2", "ajv", "ajv-formats", "big.js", "bignumber.js", "class-transformer",
		"class-validator", "clone-deep", "date-fns", "date-fns-tz", "dayjs", "decimal.js",
		"deepmerge", "dequal", "fast-deep-equal", "fp-ts", "fuse.js", "immutable", "io-ts", "joi",
		"libphonenumber-js", "lodash", "lodash-es", "luxon", "moment", "moment-timezone", "ms",
		"nanoid", "neverthrow", "numeral", "object-hash", "ramda", "rfdc", "rxjs", "superstruct",
		"ts-pattern", "type-fest", "ulid", "underscore", "uuid", "valibot", "validator", "yup", "zod",
		"@iarna/toml", "ansi-colors", "ansi-styles", "boxen", "bytes", "camelcase", "change-case",
		"chalk", "cheerio", "cli-progress", "cli-table3", "colorette", "csv-parse", "csv-stringify",
		"diff", "dompurify", "entities", "escape-string-regexp", "exceljs", "fast-xml-parser",
		"figures", "he", "highlight.js", "html-entities", "iconv-lite", "isomorphic-dompurify",
		"js-yaml", "jsdom", "json5", "kleur", "log-symbols", "markdown-it", "marked", "ora",
		"papaparse", "pdf-lib", "pdfkit", "picocolors", "pluralize", "pretty-bytes", "pretty-ms",
		"prismjs", "qrcode", "remark", "sanitize-html", "slugify", "smol-toml", "string-width",
		"strip-ansi", "unified", "wrap-ansi", "xlsx", "xml2js", "yaml", "adm-zip", "archiver",
		"async", "bluebird", "chokidar", "del", "eventemitter3", "fast-glob", "file-type", "fs-extra",
		"glob", "globby", "graceful-fs", "jszip", "lru-cache", "micromatch", "mime", "mime-types",
		"minimatch", "mitt", "mkdirp", "p-limit", "p-map", "p-queue", "p-retry", "picomatch",
		"quick-lru", "rimraf", "tar", "tmp", "axios", "cross-fetch", "form-data", "got",
		"isomorphic-fetch", "ky", "node-fetch", "qs", "query-string", "socket.io-client",
		"superagent", "supertest", "argon2", "bcrypt", "bcryptjs", "crypto-js", "ejs", "handlebars",
		"jose", "jsonwebtoken", "mustache", "nunjucks", "pino", "pug", "winston", "better-sqlite3",
		"ioredis", "mysql2", "redis", "sqlite3", "@babel/runtime", "@faker-js/faker", "@jest/globals",
		"@testing-library/jest-dom", "@testing-library/react", "@testing-library/user-event", "chai",
		"core-js", "jest", "mocha", "nock", "reflect-metadata", "regenerator-runtime", "sinon",
		"source-map-support", "tslib", "vitest",
	} {
		routesKnownInert[p] = true
	}
}
