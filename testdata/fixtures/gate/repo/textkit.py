def shout(text: str) -> str:
    if len(text) == 0:
        raise ValueError("text must not be empty")
    return text + "!"


def grade(score: int) -> str:
    if score < 0:
        raise ValueError("score must not be negative")
    if score >= 90:
        return "excellent result"
    if score >= 60:
        return "passing result"
    return "failing result"


def half(x: float) -> float:
    return x / 2
