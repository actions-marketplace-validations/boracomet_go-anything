from typing import Optional


class Lru:
    def __init__(self, capacity: int) -> None:
        if capacity < 0:
            raise ValueError('capacity')
        self._capacity = capacity
        self._items: dict[str, int] = {}

    def get(self, key: str) -> Optional[int]:
        if key not in self._items:
            return None
        value = self._items.pop(key)
        self._items[key] = value
        return value

    def set(self, key: str, value: int) -> None:
        self._items.pop(key, None)
        self._items[key] = value
        if len(self._items) > self._capacity:
            del self._items[next(iter(self._items))]

    def size(self) -> int:
        return len(self._items)
