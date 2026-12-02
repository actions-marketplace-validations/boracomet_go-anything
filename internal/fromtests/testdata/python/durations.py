import re

_PART = re.compile(r"(\d+)([hms])")
_SECONDS = {"h": 3600, "m": 60, "s": 1}


def parse_duration(text):
    """Seconds in a duration written as `1h30m`, `90s` or `2h`."""
    text = text.strip()
    if not text:
        raise ValueError("empty duration")
    total, at = 0, 0
    for m in _PART.finditer(text):
        if m.start() != at:
            raise ValueError(f"bad duration: {text!r}")
        total += int(m.group(1)) * _SECONDS[m.group(2)]
        at = m.end()
    if at != len(text):
        raise ValueError(f"bad duration: {text!r}")
    return total


def format_duration(seconds, *, short=False):
    """The duration back as text: `1h30m`, or `1:30:00` when short."""
    if seconds < 0:
        raise ValueError("negative duration")
    h, rest = divmod(seconds, 3600)
    m, s = divmod(rest, 60)
    if short:
        return f"{h}:{m:02d}:{s:02d}"
    parts = [f"{n}{u}" for n, u in ((h, "h"), (m, "m"), (s, "s")) if n]
    return "".join(parts) or "0s"
