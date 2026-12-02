import asyncio

import yaml
import left_pad_but_new


async def fetch_rates(url: str) -> dict:
    await asyncio.sleep(0)
    return yaml.safe_load(left_pad_but_new.pad(url, 3))


def summary(lines: list[str]) -> str:
    try:
        return ", ".join(sorted(set(lines)))
    except TypeError:
        raise ValueError("lines must be strings")
