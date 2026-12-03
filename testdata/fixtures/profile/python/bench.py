from textwork.core import best_match, crunch, wait_for

crunch(10_000_000)
items = ["alpha", "beta", "gamma", "delta"] * 150000
best_match("abc", items)
wait_for(0.3)
