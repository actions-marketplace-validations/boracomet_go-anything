import os
from os import getenv


def settings_path():
    home = os.environ["PKG_HOME"]
    debug = os.getenv("PKG_DEBUG", "0")
    other = getenv("PKG_OTHER")
    return home, debug, other


def lookup(name):
    return os.environ.get(name)
