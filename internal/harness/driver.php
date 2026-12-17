namespace {
    use GoAnything\Codec;

    // go-anything's PHP driver: runs calls on the original or on the Go port (through its wrapper)
    // and writes what each did, one JSON line per call, to file descriptor 3 (docs/wire.md, "The
    // drivers"). It is rust-anything's DRIVER_PHP with the comparison moved to Go.
    //
    //   php driver.php <inputs.json> original <targets.json> <classes.json|-> -
    //   php driver.php <inputs.json> port     <targets.json> <classes.json|-> <wrapper.php>
    \ini_set('display_errors', 'stderr');
    [, $inputsPath, $mode, $targetsPath, $classmapPath, $wrapper, $minMs] = \array_pad($argv, 7, '-');

    // The child process of `bench` times the port and answers on standard output.
    $out = $mode === 'bench-port' ? \STDOUT : \fopen('php://fd/3', 'w');
    function go_anything_emit(array $line): void
    {
        global $out;
        \fwrite($out, \json_encode($line, Codec::FLAGS | \JSON_INVALID_UTF8_SUBSTITUTE | \JSON_PARTIAL_OUTPUT_ON_ERROR) . "\n");
        \fflush($out);
    }

    if ($mode === 'original' && \is_file(\getcwd() . '/vendor/autoload.php')) {
        require_once \getcwd() . '/vendor/autoload.php';
    }
    if ($classmapPath !== '-' && $classmapPath !== '') {
        // The project's own types the wrapper does not replace, found by name as an autoloader would.
        $classmap = \json_decode(\file_get_contents($classmapPath), true, Codec::DEPTH, \JSON_THROW_ON_ERROR);
        \spl_autoload_register(static function (string $name) use ($classmap): void {
            $file = $classmap[\strtolower($name)] ?? null;
            if ($file !== null) {
                require_once $file;
            }
        });
    }
    $inputs = \json_decode(\file_get_contents($inputsPath), true, Codec::DEPTH, \JSON_THROW_ON_ERROR);
    $targets = \json_decode(\file_get_contents($targetsPath), true, Codec::DEPTH, \JSON_THROW_ON_ERROR);
    if ($mode === 'port' || $mode === 'bench-port') {
        require_once $wrapper;
    }

    function go_anything_params(string $target): array
    {
        if (\str_contains($target, '::')) {
            [$class, $method] = \explode('::', $target, 2);
            return (new \ReflectionMethod($class, $method))->getParameters();
        }
        return (new \ReflectionFunction($target))->getParameters();
    }

    function go_anything_args(string $target, array $c): array
    {
        $args = \array_values($c['args'] ?? []);
        $params = null;
        while ($args && \is_array(\end($args)) && \array_key_exists('$undefined', \end($args))) {
            $params ??= go_anything_params($target);
            $idx = \count($args) - 1;
            if (isset($params[$idx]) && !$params[$idx]->isOptional()) {
                break;
            }
            \array_pop($args);
        }
        $out = [];
        $named = false;
        foreach ($args as $i => $arg) {
            if (\is_array($arg) && \count($arg) === 1 && \array_key_exists('$undefined', $arg)) {
                $params ??= go_anything_params($target);
                if (isset($params[$i]) && !$params[$i]->isOptional()) {
                    // Required nullable parameter (`?int $x`): pass null instead of omitting (#1729).
                    if ($named) {
                        $out[$params[$i]->getName()] = null;
                    } else {
                        $out[] = null;
                    }
                    continue;
                }
                $named = true;
                continue;
            }
            if ($named) {
                $params ??= go_anything_params($target);
                $out[isset($params[$i]) ? $params[$i]->getName() : $i] = Codec::dec($arg);
            } else {
                $out[] = Codec::dec($arg);
            }
        }
        return $out;
    }

    function go_anything_state(array $args): string
    {
        return \json_encode(Codec::enc($args), Codec::FLAGS | \JSON_INVALID_UTF8_SUBSTITUTE | \JSON_PARTIAL_OUTPUT_ON_ERROR);
    }

    function go_anything_call(string $target, array $c): array
    {
        $args = go_anything_args($target, $c);
        $before = go_anything_state($args);
        \ob_start();
        try {
            $result = ['ok' => Codec::enc($target(...$args))];
        } catch (\Throwable $e) {
            $result = ['error' => $e->getMessage(), 'error_type' => \get_class($e)];
        } finally {
            $printed = \ob_get_clean();
        }
        $after = Codec::enc($args);
        if (go_anything_state($args) !== $before) {
            $result['args_after'] = $after;
        }
        if (\is_string($printed) && $printed !== '') {
            $result['stdout'] = $printed;
        }
        $result['now'] = ['args_after' => $after];
        return $result;
    }

    // Times whole passes over each function's recorded arguments (decoded once: only the calls are
    // timed) until $minMs milliseconds have passed; errors count as calls. Returns ns per call.
    function go_anything_time(array $targets, array $inputs, int $minMs): array
    {
        $groups = [];
        foreach ($inputs['cases'] as $c) {
            if (isset($c['fn']) && \is_callable($targets[$c['fn']] ?? null)) {
                $groups[$c['fn']][] = go_anything_args($targets[$c['fn']], $c);
            }
        }
        $result = [];
        foreach ($groups as $name => $prepared) {
            $target = $targets[$name];
            $once = function () use ($target, $prepared) {
                \ob_start();
                foreach ($prepared as $args) {
                    try {
                        $target(...$args);
                    } catch (\Throwable $e) {
                    }
                }
                \ob_end_clean();
            };
            $once();
            $passes = 0;
            $start = \hrtime(true);
            while (true) {
                $once();
                $passes++;
                $elapsed = \hrtime(true) - $start;
                if ($elapsed / 1e6 >= $minMs) {
                    $result[$name] = ['cases' => \count($prepared), 'ns' => $elapsed / ($passes * \count($prepared))];
                    break;
                }
            }
        }
        return $result;
    }

    if ($mode === 'bench-port') {
        \fwrite($out, \json_encode(go_anything_time($targets, $inputs, (int) $minMs), Codec::FLAGS | \JSON_FORCE_OBJECT));
        exit(0);
    }
    if ($mode === 'bench') {
        // PHP cannot hold the original and the wrapper (they declare the same functions): the
        // original is timed here, the port in a child process.
        foreach ($inputs['cases'] as $c) {
            if (isset($c['module'])) {
                require_once $c['module'];
            }
        }
        $original = go_anything_time($targets, $inputs, (int) $minMs);
        $child = \proc_open(
            [\PHP_BINARY, '-d', 'memory_limit=-1', '-d', 'display_errors=stderr', '-d', 'ffi.enable=1', $argv[0], $inputsPath, 'bench-port', $targetsPath, $classmapPath, $wrapper, $minMs],
            [1 => ['pipe', 'w'], 2 => \STDERR],
            $pipes
        );
        $answer = \stream_get_contents($pipes[1]);
        if (\proc_close($child) !== 0) {
            \fwrite(\STDERR, "go-anything: the php process that times the port failed\n");
            exit(2);
        }
        $port = \json_decode($answer, true, Codec::DEPTH, \JSON_THROW_ON_ERROR);
        $rows = [];
        foreach ($original as $name => $o) {
            if (isset($port[$name])) {
                $rows[] = ['fn' => $name, 'cases' => $o['cases'], 'original_ns' => $o['ns'], 'go_ns' => $port[$name]['ns'], 'speedup' => $o['ns'] / $port[$name]['ns']];
            }
        }
        go_anything_emit(['rows' => $rows]);
        exit(0);
    }

    $loaded = [];
    foreach ($inputs['cases'] as $index => $c) {
        $target = $targets[$c['fn']] ?? null;
        // The module is imported before the case's time limit starts.
        if ($mode === 'original' && isset($c['module']) && !isset($loaded[$c['module']])) {
            $loaded[$c['module']] = true;
            require_once $c['module'];
        }
        go_anything_emit(['start' => $index]);
        if (!\is_string($target) || !\is_callable($target)) {
            go_anything_emit(['i' => $index, 'missing' => true]);
            continue;
        }
        $result = go_anything_call($target, $c);
        $result['i'] = $index;
        go_anything_emit($result);
    }
}
