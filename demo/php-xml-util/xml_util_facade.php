<?php

namespace XmlUtilFacade;

require_once __DIR__ . '/XML/Util.php';

/**
 * The string functions of PEAR's XML_Util as plain functions: what a caller that wants them
 * without the class writes, and what go-anything ports (a class that is not final, with `define`s
 * beside it, cannot be replaced by a wrapper). Each one calls XML_Util itself.
 */

/**
 * `$mode` is XML_Util's XML_UTIL_ENTITIES_NONE (0), _XML (1) or _XML_REQUIRED (2). The HTML mode
 * (3) goes through htmlentities() and its tables, which this facade leaves out.
 */
function replace_entities(string $string, int $mode = 1): string
{
    check_mode($mode);
    return \XML_Util::replaceEntities($string, $mode);
}

function reverse_entities(string $string, int $mode = 1): string
{
    check_mode($mode);
    return \XML_Util::reverseEntities($string, $mode);
}

function create_end_element(string $qname): string
{
    return \XML_Util::createEndElement($qname);
}

function create_comment(string $content): string
{
    return \XML_Util::createComment($content);
}

function create_cdata_section(string $data): string
{
    return \XML_Util::createCDataSection($data);
}

/**
 * @return array<string, string|null>
 */
function split_qualified_name(string $qname, ?string $default_ns = null): array
{
    return \XML_Util::splitQualifiedName($qname, $default_ns);
}

function is_valid_name(string $name): bool
{
    return \XML_Util::isValidName($name) === true;
}

function xml_declaration(string $version = '1.0', ?string $encoding = null, ?bool $standalone = null): string
{
    return \XML_Util::getXMLDeclaration($version, $encoding, $standalone);
}

function check_mode(int $mode): void
{
    if ($mode < 0 || $mode > 2) {
        throw new \InvalidArgumentException('mode must be 0, 1 or 2, got ' . $mode);
    }
}
