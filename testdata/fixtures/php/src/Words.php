<?php

declare(strict_types=1);

namespace Acme\Text;

final class Words
{
    public static function repeat(string $s, int $n, string $sep = ''): string
    {
        if ($n < 0 || $n > 1000) {
            throw new \InvalidArgumentException('n must be between 0 and 1000');
        }
        return implode($sep, array_fill(0, $n, $s));
    }

    public static function shout(string $s): string
    {
        return strtoupper($s) . '!';
    }
}
