"""A small package: what its __init__ re-exports is public."""
from .core import slugify, Box
from .config import settings_path

__version__ = "0.1.0"
