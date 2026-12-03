from shop import tax


def price_with_tax(net: float, region: str) -> float:
    return round(net * (1 + tax.rate(region)), 2)


def total(prices: list[float], region: str) -> float:
    out = 0.0
    for p in prices:
        out += price_with_tax(p, region)
    return out
