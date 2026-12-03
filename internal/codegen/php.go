package codegen

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/php"
)

func init() { Wrappers.Register(core.LangPHP, phpWrapper{}) }

// phpWrapper is PHP's Wrapper: php/<name>.php, a file that redeclares the original's functions
// and static methods with the original's parameters and calls the Go library through PHP's FFI
// extension. Require it in place of the original files it bridges.
type phpWrapper struct{}

func (phpWrapper) Files(m *core.Manifest, root string, _ bool) (map[string][]byte, error) {
	if len(m.Batches) > 0 {
		// rust-anything's ensure_batch_support: the PHP wrapper has no batch classes.
		return nil, fmt.Errorf("`--batch` is not available for PHP units yet")
	}
	code, err := PHPWrapper(m, root)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{PHPWrapperPath(m): []byte(code)}, nil
}

// A PHP value reaches the wire as JSON: nil is null, numbers are floats and ints as PHP
// writes them (`1.0` stays a float), bytes and paths have no wire marker.
func (phpWrapper) NoneIsNull() bool           { return true }
func (phpWrapper) WireBytes() bool            { return false }
func (phpWrapper) FloatNumbers() bool         { return false }
func (phpWrapper) BatchCheckEncoders() string { return "" }
func (phpWrapper) NothingType() string        { return "void" }
func (phpWrapper) BytesType() string          { return "" }

// PHPWrapperPath is the wrapper's file, relative to the port module.
func PHPWrapperPath(m *core.Manifest) string { return filepath.Join("php", LibName(m)+".php") }

// phpNative is the class that holds the library.
func phpNative(m *core.Manifest) string {
	var b strings.Builder
	up := true
	for _, c := range LibName(m) {
		switch {
		case c == '_' || c == '-':
			up = true
		case up:
			b.WriteString(strings.ToUpper(string(c)))
			up = false
		default:
			b.WriteRune(c)
		}
	}
	return "Native" + b.String()
}

// PHPTargets maps each export's name to the callable the driver and the wrapper name:
// `Acme\Text\slugify` or `Acme\Text\Words::count`. It reads the original's files for where each
// export is declared.
func PHPTargets(m *core.Manifest, root string) (map[string]string, error) {
	decls, err := phpDecls(m, root)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range m.Exports {
		d, ok := decls[phpKey(e)]
		if !ok {
			return nil, fmt.Errorf("`%s` is not declared at %s:%d any more: run `%s bridge --force` again", e.Name, e.File, e.Line, core.Name)
		}
		out[e.Name] = d.Target()
	}
	return out, nil
}

func phpKey(e core.Export) string { return fmt.Sprintf("%s:%d", e.File, e.Line) }

// phpDecls reads where the manifest's exports are declared, by file and line.
func phpDecls(m *core.Manifest, root string) (map[string]php.Decl, error) {
	out := map[string]php.Decl{}
	read := map[string]bool{}
	for _, e := range m.Exports {
		if read[e.File] {
			continue
		}
		read[e.File] = true
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(e.File)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", e.File, err)
		}
		_, decls := php.Read(e.File, data)
		for _, d := range decls {
			out[fmt.Sprintf("%s:%d", e.File, d.Line)] = d
		}
	}
	return out, nil
}

const phpCodec = `namespace GoAnything {
    if (!\class_exists(Codec::class, false)) {
        final class Codec
        {
            public const FLAGS = \JSON_PRESERVE_ZERO_FRACTION | \JSON_THROW_ON_ERROR
                | \JSON_UNESCAPED_SLASHES | \JSON_UNESCAPED_UNICODE;
            public const DEPTH = 100000;

            public static function enc($v)
            {
                if (\is_float($v)) {
                    if (\is_nan($v)) {
                        return ['$num' => 'NaN'];
                    }
                    if (\is_infinite($v)) {
                        return ['$num' => $v > 0 ? 'Infinity' : '-Infinity'];
                    }
                    if ($v == 0.0 && \fdiv(1.0, $v) < 0) {
                        return ['$num' => '-0'];
                    }
                    return $v;
                }
                if (\is_array($v)) {
                    $out = [];
                    foreach ($v as $k => $x) {
                        $out[$k] = self::enc($x);
                    }
                    return $out;
                }
                if (\is_object($v)) {
                    return ['$object' => \get_class($v)];
                }
                if (\is_resource($v)) {
                    return ['$resource' => \get_resource_type($v)];
                }
                return $v;
            }

            public static function dec($v)
            {
                if (!\is_array($v)) {
                    return $v;
                }
                if (\count($v) === 1 && \array_key_exists('$num', $v)) {
                    return ['NaN' => \NAN, 'Infinity' => \INF, '-Infinity' => -\INF, '-0' => -0.0][$v['$num']];
                }
                if (\count($v) === 1 && \array_key_exists('$undefined', $v)) {
                    return null;
                }
                $out = [];
                foreach ($v as $k => $x) {
                    $out[$k] = self::dec($x);
                }
                return $out;
            }

            public static function json($v): string
            {
                return \json_encode(self::enc($v), self::FLAGS | \JSON_INVALID_UTF8_SUBSTITUTE);
            }

            public static function error(string $message): \Throwable
            {
                if (\preg_match('/^\\\\?([A-Za-z_][A-Za-z0-9_]*(?:\\\\[A-Za-z_][A-Za-z0-9_]*)*): (.*)$/s', $message, $m)
                    && \class_exists($m[1])
                    && \is_subclass_of($m[1], \Throwable::class)
                ) {
                    try {
                        return new $m[1]($m[2]);
                    } catch (\Throwable $e) {
                    }
                }
                return new \RuntimeException($message);
            }
        }
    }
}
`

// PHPCodec is the namespace that holds the value codec: the wrapper and the driver both carry it.
func PHPCodec() string { return phpCodec }

type phpEntry struct{ signature, body string }

// PHPWrapper is php/<name>.php.
func PHPWrapper(m *core.Manifest, root string) (string, error) {
	funcs, err := Plan(m)
	if err != nil {
		return "", err
	}
	decls, err := phpDecls(m, root)
	if err != nil {
		return "", err
	}
	lib := LibName(m)
	class := phpNative(m)
	var out strings.Builder
	fmt.Fprintf(&out, `<?php

// The Go port of `+"`%s`"+`, generated by go-anything: the same functions and static
// methods, each calling the Go library through PHP's FFI extension. Require it in place
// of the original files it bridges; classes kept in PHP stay in their own files.
// Outside the CLI, PHP allows FFI only with ffi.enable=true in php.ini: the default,
// "preload", allows it in the CLI and in preloaded scripts only.
// Regenerate with `+"`go-anything refresh`"+`.

%s
namespace GoAnything {
    final class %s
    {
        private static $ffi = null;

        public static function call(string $name, array $args): array
        {
            if (self::$ffi === null) {
                if (!\extension_loaded('ffi')) {
                    throw new \RuntimeException('go-anything: this PHP has no FFI extension, which the Go port is called through');
                }
                $file = \PHP_OS_FAMILY === 'Darwin' ? 'lib%[4]s.dylib' : (\PHP_OS_FAMILY === 'Windows' ? '%[4]s.dll' : 'lib%[4]s.so');
                $path = __DIR__ . '/../build/' . $file;
                if (!\is_file($path)) {
                    throw new \RuntimeException('go-anything: no built Go library at ' . $path . ': run `+"`go-anything build`"+`');
                }
                try {
                    self::$ffi = \FFI::cdef(
                        'char *GoAnythingCall(const char *request, size_t len, size_t *out_len); void GoAnythingFree(char *answer);',
                        $path
                    );
                } catch (\FFI\Exception $e) {
                    if (!\str_contains($e->getMessage(), 'ffi.enable')) {
                        throw $e;
                    }
                    throw new \RuntimeException(
                        'go-anything: PHP refused FFI under ' . \PHP_SAPI . ' (ffi.enable=' . \ini_get('ffi.enable') . '). '
                        . 'Outside the CLI the default ffi.enable=preload allows FFI only in preloaded scripts: set ffi.enable=true in the php.ini of this SAPI to call the Go port.',
                        0,
                        $e
                    );
                }
            }
            $request = \json_encode(['fn' => $name, 'args' => Codec::enc($args)], Codec::FLAGS | \JSON_INVALID_UTF8_SUBSTITUTE);
            $size = self::$ffi->new('size_t');
            $ptr = self::$ffi->GoAnythingCall($request, \strlen($request), \FFI::addr($size));
            if ($ptr === null) {
                throw new \RuntimeException("go-anything: no answer from `+"`$name`"+`");
            }
            try {
                $text = \FFI::string($ptr, $size->cdata);
            } finally {
                self::$ffi->GoAnythingFree($ptr);
            }
            return \json_decode($text, true, Codec::DEPTH, \JSON_THROW_ON_ERROR);
        }

        // What a call gave back: what it printed, its error or its result.
        public static function finish(array $answer)
        {
            if (($answer['stdout'] ?? '') !== '') {
                echo $answer['stdout'];
            }
            if (\array_key_exists('panic', $answer)) {
                throw new \Error('Go panic: ' . $answer['panic']);
            }
            if (\array_key_exists('error', $answer)) {
                throw Codec::error((string) $answer['error']);
            }
            return Codec::dec($answer['ok']);
        }
    }
}
`, m.Unit, phpCodec, class, lib)

	type def struct {
		function *phpEntry
		class    string
		methods  []phpEntry
	}
	var namespaces []string
	defs := map[string][]*def{}
	for _, f := range funcs {
		e := f.Export
		d, ok := decls[phpKey(e)]
		if !ok {
			return "", fmt.Errorf("`%s` is not declared at %s:%d any more: run `%s bridge --force` again", e.Name, e.File, e.Line, core.Name)
		}
		var args []string
		for _, p := range e.Params {
			args = append(args, "$"+p.Name)
		}
		response := "$__response"
		for _, p := range e.Params {
			for "$"+p.Name == response {
				response = "$_" + response[1:]
			}
		}
		var body strings.Builder
		fmt.Fprintf(&body, "{\n    %s = \\GoAnything\\%s::call(%s, [%s]);\n", response, class, phpStr(e.Name), strings.Join(args, ", "))
		for _, p := range f.Params {
			if p.Mutated {
				fmt.Fprintf(&body, "    if (\\array_key_exists(%s, %s['args_after'] ?? [])) {\n        $%s = \\GoAnything\\Codec::dec(%s['args_after'][%s]);\n    }\n",
					phpStr(p.Name), response, p.Name, response, phpStr(p.Name))
			}
		}
		fmt.Fprintf(&body, "    return \\GoAnything\\%s::finish(%s);\n}", class, response)
		vis := ""
		if d.Class != "" {
			vis = "public static "
		}
		entry := phpEntry{signature: fmt.Sprintf("%sfunction %s(%s)", vis, d.Name, d.Params), body: body.String()}
		if _, seen := defs[d.Namespace]; !seen {
			namespaces = append(namespaces, d.Namespace)
		}
		list := defs[d.Namespace]
		if d.Class == "" {
			defs[d.Namespace] = append(list, &def{function: &entry})
			continue
		}
		found := false
		for _, x := range list {
			if x.function == nil && x.class == d.Class {
				x.methods = append(x.methods, entry)
				found = true
			}
		}
		if !found {
			defs[d.Namespace] = append(list, &def{class: d.Class, methods: []phpEntry{entry}})
		}
	}
	write := func(e phpEntry, indent string) {
		lines := strings.Split(e.signature, "\n")
		fmt.Fprintf(&out, "%s%s\n", indent, lines[0])
		// A multiline default keeps its bytes: indenting its continuation would change a string.
		for _, l := range lines[1:] {
			fmt.Fprintf(&out, "%s\n", l)
		}
		for _, l := range strings.Split(e.body, "\n") {
			fmt.Fprintf(&out, "%s%s\n", indent, l)
		}
	}
	for _, ns := range namespaces {
		head := "namespace {"
		if ns != "" {
			head = "namespace " + ns + " {"
		}
		fmt.Fprintf(&out, "\n%s\n", head)
		for i, d := range defs[ns] {
			if i > 0 {
				out.WriteByte('\n')
			}
			if d.function != nil {
				write(*d.function, "    ")
				continue
			}
			fmt.Fprintf(&out, "    final class %s\n    {\n", d.class)
			for n, method := range d.methods {
				if n > 0 {
					out.WriteByte('\n')
				}
				write(method, "        ")
			}
			out.WriteString("    }\n")
		}
		out.WriteString("}\n")
	}
	return out.String(), nil
}

// phpStr is a PHP single-quoted string.
func phpStr(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}
