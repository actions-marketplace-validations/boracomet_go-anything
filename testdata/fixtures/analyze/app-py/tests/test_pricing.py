from shop import pricing


def test_total():
    assert pricing.total([1.0], "eu") == 1.2
