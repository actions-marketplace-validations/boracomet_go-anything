from shop import pricing

RATES = {"eu": 0.2, "us": 0.07}


def rate(region: str) -> float:
    return RATES.get(region, 0.0)


def effective(prices: list[float], region: str) -> float:
    gross = pricing.total(prices, region)
    return gross / sum(prices) - 1 if prices else 0.0
