<?php
// Times Laravel's HTTP kernel in process: the request built in PHP, handled and terminated, no
// network. Usage: php -d opcache.enable_cli=1 inprocess.php <app root> <iterations> <path>...
// Each path is handled 50 times first, then timed; prints ns per request.
$root = $argv[1];
$n = (int) $argv[2];
define('LARAVEL_START', microtime(true));
require $root . '/vendor/autoload.php';
$app = require $root . '/bootstrap/app.php';
$kernel = $app->make(Illuminate\Contracts\Http\Kernel::class);
foreach (array_slice($argv, 3) as $path) {
    $run = function () use ($kernel, $path) {
        $req = Illuminate\Http\Request::create($path, 'GET', [], [], [], ['HTTP_ACCEPT' => 'application/json']);
        $res = $kernel->handle($req);
        $kernel->terminate($req, $res);
        if ($res->getStatusCode() !== 200) {
            fwrite(STDERR, "$path: {$res->getStatusCode()}\n");
            exit(1);
        }
    };
    for ($i = 0; $i < 50; $i++) {
        $run();
    }
    $t = hrtime(true);
    for ($i = 0; $i < $n; $i++) {
        $run();
    }
    printf("%s %d ns/op\n", $path, intdiv(hrtime(true) - $t, $n));
}
