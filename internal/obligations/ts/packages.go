package ts

import (
	"strings"

	"github.com/boracomet/go-anything/internal/obligations"
)

// Packages no detector knows: they may declare commands, flags or routes, or read the
// environment. The reference is `ts/packages.rs`.
//
// The imported packages that no detector reads and that are not known to be inert: each can
// declare commands, flags, routes or read the environment in place of the app (`@fastify/env`,
// `routing-controllers`, `cleye`...). The core makes a site of each in every family, and removes
// those that resolve inside the repository.

// pkgNodeBuiltins are Node's built-in modules (also written `node:x`): neither a dependency nor a hidden
// surface. `process` is read by the environment and argument detector.
var pkgNodeBuiltins = []string{
	"assert",
	"async_hooks",
	"buffer",
	"child_process",
	"cluster",
	"console",
	"constants",
	"crypto",
	"dgram",
	"diagnostics_channel",
	"dns",
	"domain",
	"events",
	"fs",
	"http",
	"http2",
	"https",
	"inspector",
	"module",
	"net",
	"os",
	"path",
	"perf_hooks",
	"process",
	"punycode",
	"querystring",
	"readline",
	"repl",
	"stream",
	"string_decoder",
	"sys",
	"timers",
	"tls",
	"trace_events",
	"tty",
	"url",
	"util",
	"v8",
	"vm",
	"wasi",
	"worker_threads",
	"zlib",
}

// pkgKnownInert are the common packages known to declare no command, flag or route, and not to read the
// environment for the app. When in doubt, a package is not in it: no argument parser, router,
// middleware, framework plugin, nor configuration or environment package (`debug`, `dotenv`...).
// Some read variables for themselves (colors, HTTP proxy): those names are not settings of the app.
var pkgKnownInert = []string{
	// Interface (rendering, state, styles, components). Not `styled-components`, which reads
	// SC_ATTR, REACT_APP_SC_ATTR and SC_DISABLE_SPEEDY for the app.
	"@chakra-ui/react",
	"@emotion/css",
	"@emotion/react",
	"@emotion/styled",
	"@headlessui/react",
	"@heroicons/react",
	"@hookform/resolvers",
	"@mui/icons-material",
	"@mui/material",
	"@react-three/fiber",
	"@reduxjs/toolkit",
	"@tanstack/react-query",
	"@tanstack/react-table",
	"antd",
	"chart.js",
	"class-variance-authority",
	"classnames",
	"clsx",
	"d3",
	"formik",
	"framer-motion",
	"i18next",
	"immer",
	"jotai",
	"lit",
	"lucide-react",
	"mobx",
	"mobx-react-lite",
	"preact",
	"react",
	"react-chartjs-2",
	"react-dom",
	"react-dropzone",
	"react-hook-form",
	"react-hot-toast",
	"react-i18next",
	"react-icons",
	"react-markdown",
	"react-redux",
	"react-select",
	"react-toastify",
	"recharts",
	"recoil",
	"redux",
	"solid-js",
	"sonner",
	"svelte",
	"swr",
	"tailwind-merge",
	"three",
	"vue",
	"zustand",
	// Utilities, dates, identifiers, data validation.
	"@paralleldrive/cuid2",
	"ajv",
	"ajv-formats",
	"big.js",
	"bignumber.js",
	"class-transformer",
	"class-validator",
	"clone-deep",
	"date-fns",
	"date-fns-tz",
	"dayjs",
	"decimal.js",
	"deepmerge",
	"dequal",
	"fast-deep-equal",
	"fp-ts",
	"fuse.js",
	"immutable",
	"io-ts",
	"joi",
	"libphonenumber-js",
	"lodash",
	"lodash-es",
	"luxon",
	"moment",
	"moment-timezone",
	"ms",
	"nanoid",
	"neverthrow",
	"numeral",
	"object-hash",
	"ramda",
	"rfdc",
	"rxjs",
	"superstruct",
	"ts-pattern",
	"type-fest",
	"ulid",
	"underscore",
	"uuid",
	"valibot",
	"validator",
	"yup",
	"zod",
	// Text, terminal, file formats.
	"@iarna/toml",
	"ansi-colors",
	"ansi-styles",
	"boxen",
	"bytes",
	"camelcase",
	"change-case",
	"chalk",
	"cheerio",
	"cli-progress",
	"cli-table3",
	"colorette",
	"csv-parse",
	"csv-stringify",
	"diff",
	"dompurify",
	"entities",
	"escape-string-regexp",
	"exceljs",
	"fast-xml-parser",
	"figures",
	"he",
	"highlight.js",
	"html-entities",
	"iconv-lite",
	"isomorphic-dompurify",
	"js-yaml",
	"jsdom",
	"json5",
	"kleur",
	"log-symbols",
	"markdown-it",
	"marked",
	"ora",
	"papaparse",
	"pdf-lib",
	"pdfkit",
	"picocolors",
	"pluralize",
	"pretty-bytes",
	"pretty-ms",
	"prismjs",
	"qrcode",
	"remark",
	"sanitize-html",
	"slugify",
	"smol-toml",
	"string-width",
	"strip-ansi",
	"unified",
	"wrap-ansi",
	"xlsx",
	"xml2js",
	"yaml",
	// Files, archives, asynchrony, cache.
	"adm-zip",
	"archiver",
	"async",
	"bluebird",
	"chokidar",
	"del",
	"eventemitter3",
	"fast-glob",
	"file-type",
	"fs-extra",
	"glob",
	"globby",
	"graceful-fs",
	"jszip",
	"lru-cache",
	"micromatch",
	"mime",
	"mime-types",
	"minimatch",
	"mitt",
	"mkdirp",
	"p-limit",
	"p-map",
	"p-queue",
	"p-retry",
	"picomatch",
	"quick-lru",
	"rimraf",
	"tar",
	"tmp",
	// HTTP clients (they call routes, they do not declare any).
	"axios",
	"cross-fetch",
	"form-data",
	"got",
	"isomorphic-fetch",
	"ky",
	"node-fetch",
	"qs",
	"query-string",
	"socket.io-client",
	"superagent",
	"supertest",
	// Cryptography, tokens, templates, logs.
	"argon2",
	"bcrypt",
	"bcryptjs",
	"crypto-js",
	"ejs",
	"handlebars",
	"jose",
	"jsonwebtoken",
	"mustache",
	"nunjucks",
	"pino",
	"pug",
	"winston",
	// Databases (clients that do not read the environment). Not `pg` (PGHOST, PGUSER,
	// PGPASSWORD... when the app does not pass them), nor what loads it for the app (`knex`,
	// `sequelize`, `drizzle-orm`), nor `mongodb` and `mongoose` (AWS credentials read from the
	// environment for MONGODB-AWS), nor `nodemailer` (ETHEREAL_API, ETHEREAL_API_KEY...
	// for test accounts).
	"better-sqlite3",
	"ioredis",
	"mysql2",
	"redis",
	"sqlite3",
	// Runtime and tests.
	"@babel/runtime",
	"@faker-js/faker",
	"@jest/globals",
	"@testing-library/jest-dom",
	"@testing-library/react",
	"@testing-library/user-event",
	"chai",
	"core-js",
	"jest",
	"mocha",
	"nock",
	"reflect-metadata",
	"regenerator-runtime",
	"sinon",
	"source-map-support",
	"tslib",
	"vitest",
}

// pkgFileRouted are the servers the detector reads otherwise than through their calls: file-based
// routes (fileConvention) or hand-written routing (manual.go).
var pkgFileRouted = []string{"koa", "next", "nuxt", "@sveltejs/kit"}

// pkgIsRead: a package the detector reads, or reports with its own site.
func pkgIsRead(pkg string) bool {
	return containsStr(frameworks, pkg) ||
		containsStr(commanderPackages, pkg) ||
		pkg == "yargs" ||
		containsStr(unsupportedParsers, pkg) ||
		containsStr(envLibraries, pkg) ||
		containsStr(otherServers, pkg) ||
		hasPrefixIn(otherServerPrefixes, pkg) ||
		containsStr(pkgFileRouted, pkg) ||
		strings.HasPrefix(pkg, "@remix-run/")
}

// pkgReportedOnUse: a read package that has a site only if it is used (libraryUsed).
func pkgReportedOnUse(pkg string) bool {
	return containsStr(envLibraries, pkg) ||
		containsStr(otherServers, pkg) ||
		hasPrefixIn(otherServerPrefixes, pkg)
}

// reportUnknownPackages fills out.UnknownPackages: one package per file, at its first line. An
// environment library or a server without a detector, loaded for its effect (`import
// "x/register"`), has no site of use: it is set here, because the import alone runs it. An import
// that binds a name never used has none: TypeScript erases it.
func (c *collector) reportUnknownPackages() {
	seen := map[string]bool{}
	var unknown []obligations.UnknownPackage
	type loadedPkg struct {
		pkg  string
		line int
	}
	var loaded []loadedPkg
	for _, value := range c.imports.values {
		pkg := value.pkg
		if isRelativePackage(pkg) || value.builtinPrefix || containsStr(pkgNodeBuiltins, pkg) {
			continue
		}
		if pkgIsRead(pkg) {
			if value.bare && pkgReportedOnUse(pkg) {
				loaded = append(loaded, loadedPkg{pkg, value.line})
			}
		} else if !containsStr(pkgKnownInert, pkg) && !seen[pkg] {
			seen[pkg] = true
			unknown = append(unknown, obligations.UnknownPackage{Package: pkg, Line: value.line})
		}
	}
	for _, l := range loaded {
		if !c.reportedLibs[l.pkg] {
			c.libraryUsed(l.pkg, l.line)
		}
	}
	c.out.UnknownPackages = unknown
}
