<?php

// Writes the calls `record --inputs` is given: what a caller of the facade writes (markup,
// entities, qualified names, declarations) and the edges of each function. Run:
//     php gen_inputs.php > inputs.jsonl && cat examples.jsonl >> inputs.jsonl

$texts = [
    '', 'plain', 'a < b & c > d', '"quoted" and \'single\'', '&amp; &lt; &gt; &quot; &apos; &amp;lt;',
    '&amp;amp;', '&unknown; &#65; &#x41;', "line\nbreak\ttab", 'caf' . "\u{e9}" . ' na' . "\u{ef}" . 've', "\u{1f600} emoji", 'ends with &',
    ']]>', 'a]]>b]]>c', ']]', 'x]]]]>y', '<![CDATA[inside]]>', '-->', '<!-- nested -->', '--', 'xml:lang',
];
$names = [
    '', 'a', '_', '_a', 'a-b', 'a.b', 'a_b', 'a1', '1a', '-a', '.a', 'a b', 'a:b', 'ns:tag', 'ns:', ':tag', 'a:b:c',
    'xml:lang', "caf\u{e9}", "\u{e9}", 'A', 'Z9', 'a--', 'a..', 'a:b-c.d_e', 'a:1', 'a-b:c',
];
$calls = [];
foreach ($texts as $t) {
    foreach ([0, 1, 2, 3, -1, 7] as $mode) {
        $calls[] = ['fn' => 'replace_entities', 'args' => [$t, $mode]];
        $calls[] = ['fn' => 'reverse_entities', 'args' => [$t, $mode]];
    }
    $calls[] = ['fn' => 'replace_entities', 'args' => [$t]];
    $calls[] = ['fn' => 'reverse_entities', 'args' => [$t]];
    $calls[] = ['fn' => 'create_comment', 'args' => [$t]];
    $calls[] = ['fn' => 'create_cdata_section', 'args' => [$t]];
}
foreach ($names as $n) {
    $calls[] = ['fn' => 'is_valid_name', 'args' => [$n]];
    $calls[] = ['fn' => 'create_end_element', 'args' => [$n]];
    $calls[] = ['fn' => 'split_qualified_name', 'args' => [$n]];
    $calls[] = ['fn' => 'split_qualified_name', 'args' => [$n, 'default']];
    $calls[] = ['fn' => 'split_qualified_name', 'args' => [$n, null]];
}
foreach (['1.0', '1.1', '', '1 & 2', '"1"'] as $version) {
    foreach ([null, 'UTF-8', 'ISO-8859-1', 'a"b'] as $encoding) {
        foreach ([null, true, false] as $standalone) {
            $calls[] = ['fn' => 'xml_declaration', 'args' => [$version, $encoding, $standalone]];
        }
    }
}
$calls[] = ['fn' => 'xml_declaration', 'args' => []];
foreach ($calls as $call) {
    echo json_encode($call, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_PRESERVE_ZERO_FRACTION), "\n";
}
