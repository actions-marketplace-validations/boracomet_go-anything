PIN_CASE = None


def pin_clock():
    """go-anything --pin-clock: with GO_ANYTHING_NOW_MS set, a fixed clock and mulberry32 behind
    `random`, restarted from GO_ANYTHING_SEED by PIN_CASE before each case (go-anything's
    internal/pin)."""
    global PIN_CASE
    now = os.environ.get("GO_ANYTHING_NOW_MS")
    if now is None:
        return
    import datetime as dt
    import random as rnd
    import time
    now_ms = int(now)
    seconds = now_ms / 1000
    seed = int(os.environ.get("GO_ANYTHING_SEED", "0")) & 0xFFFFFFFF
    time.time = lambda: seconds
    time.time_ns = lambda: now_ms * 1_000_000
    base_datetime, base_date = dt.datetime, dt.date

    def pinned_type(base, methods):
        class Meta(type):
            def __instancecheck__(cls, obj):
                return isinstance(obj, base)

            def __subclasscheck__(cls, sub):
                return issubclass(sub, base)

        pinned = Meta(base.__name__, (base,), {k: classmethod(f) for k, f in methods.items()})
        pinned.__module__ = base.__module__
        return pinned

    dt.datetime = pinned_type(base_datetime, {
        "now": lambda cls, tz=None: base_datetime.fromtimestamp(seconds, tz),
        "utcnow": lambda cls: base_datetime.fromtimestamp(seconds, dt.timezone.utc).replace(tzinfo=None),
        "today": lambda cls: base_datetime.fromtimestamp(seconds),
    })
    dt.date = pinned_type(base_date, {"today": lambda cls: base_date.fromtimestamp(seconds)})
    state = [seed]

    def next_u32():
        s = (state[0] + 0x6D2B79F5) & 0xFFFFFFFF
        state[0] = s
        t = ((s ^ (s >> 15)) * (s | 1)) & 0xFFFFFFFF
        t ^= (t + ((t ^ (t >> 7)) * (t | 61))) & 0xFFFFFFFF
        return t ^ (t >> 14)

    class Pinned(rnd.Random):
        def seed(self, *args, **kwargs):
            self.gauss_next = None

        def random(self):
            return next_u32() / 4294967296

        def getrandbits(self, k):
            if k < 0:
                raise ValueError("number of bits must be non-negative")
            out, shift = 0, 0
            while k > 0:
                r = next_u32()
                if k < 32:
                    r >>= 32 - k
                out |= r << shift
                shift += 32
                k -= 32
            return out

    inst = Pinned()
    for name in rnd.__all__:
        if not isinstance(getattr(rnd, name, None), type) and callable(getattr(inst, name, None)):
            setattr(rnd, name, getattr(inst, name))

    def pin_case(index):
        state[0] = seed
        inst.gauss_next = None
        os.environ["GO_ANYTHING_CASE"] = str(index)

    PIN_CASE = pin_case
