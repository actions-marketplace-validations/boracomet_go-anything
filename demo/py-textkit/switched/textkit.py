"""textkit, answered by the Go port.

`go-anything enable` (milestone M2) will switch callers over by adding one removable block to the
original `textkit.py`. Until it exists, this module does the same from outside: with this
folder first on the import path, `import textkit` gets the Go port and the original file is
untouched. `run_switched.py` runs cli.py that way.
"""

import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "go", "textkit-go", "python"))

from textkit_go import format_number, parse_kv, title_case, wrap  # noqa: E402

__all__ = ["format_number", "parse_kv", "title_case", "wrap"]
