import sys

import orjson

from shop import pricing


def main(argv):
    prices = [float(a) for a in argv[1:]]
    sys.stdout.write(orjson.dumps({"total": pricing.total(prices, "eu")}).decode() + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
