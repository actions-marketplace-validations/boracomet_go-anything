<?php

// Reads one JSON call per line ({"fn": ..., "args": [...]}) and prints one JSON answer per line.
// The app picks the file that provides the functions: the facade over XML_Util, or, in place of
// it, the Go port's wrapper (PHP cannot rebind a function once the original is loaded, so
// go-anything has no `enable` for PHP: require the wrapper where the app required the original).
require_once getenv('XML_UTIL_FACADE') ?: __DIR__ . '/xml_util_facade.php';

const FUNCTIONS = [
    'replace_entities', 'reverse_entities', 'create_end_element', 'create_comment',
    'create_cdata_section', 'split_qualified_name', 'is_valid_name', 'xml_declaration',
];

foreach (file('php://stdin', FILE_IGNORE_NEW_LINES) as $line) {
    if (trim($line) === '') {
        continue;
    }
    $call = json_decode($line, true);
    try {
        if (!in_array($call['fn'], FUNCTIONS, true)) {
            throw new LookupException('unknown function ' . $call['fn']);
        }
        $out = ['ok' => ('XmlUtilFacade\\' . $call['fn'])(...$call['args'])];
    } catch (Throwable $e) {
        $out = ['error' => get_class($e) . ': ' . $e->getMessage()];
    }
    echo json_encode($out, JSON_PRESERVE_ZERO_FRACTION | JSON_INVALID_UTF8_SUBSTITUTE | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE), "\n";
}

final class LookupException extends Exception
{
}
