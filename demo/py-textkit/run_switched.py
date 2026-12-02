"""Runs cli.py, unchanged, with `import textkit` answered by the Go port.

The folder a script lives in comes first on Python's import path, so setting PYTHONPATH is not
enough to put `switched/textkit.py` in front of the original next to cli.py. This puts it first
and then runs cli.py as the main program:

    python3 run_switched.py < examples.jsonl
"""

import os
import runpy
import sys

here = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(here, "switched"))
runpy.run_path(os.path.join(here, "cli.py"), run_name="__main__")
