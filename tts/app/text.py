"""Text preparation for Silero: sentence splitting that respects the model's input limit."""
import re

# Silero v4 handles roughly 1000 characters per call; stay well below it.
MAX_CHARS = 800

_SENTENCE_END = re.compile(r"(?<=[.!?…])\s+")
_CLAUSE_END = re.compile(r"(?<=[,;:—–])\s+")


def split_text(text: str, limit: int = MAX_CHARS) -> list[str]:
    """Split text into chunks of at most `limit` characters.

    Prefers sentence boundaries, then clause boundaries, then plain whitespace, so a cut never
    lands in the middle of a word. A single word longer than `limit` is hard-cut as a last resort.
    """
    text = " ".join(text.split())
    if not text:
        return []
    chunks: list[str] = []
    for sentence in _SENTENCE_END.split(text):
        chunks.extend(_fit(sentence, limit))
    return _pack(chunks, limit)


def _fit(piece: str, limit: int) -> list[str]:
    if len(piece) <= limit:
        return [piece]
    for pattern in (_CLAUSE_END, re.compile(r"\s+")):
        parts = pattern.split(piece)
        if len(parts) > 1:
            out: list[str] = []
            current = ""
            for part in parts:
                candidate = f"{current} {part}".strip()
                if len(candidate) <= limit:
                    current = candidate
                else:
                    if current:
                        out.append(current)
                    current = part
            if current:
                out.append(current)
            if all(len(p) <= limit for p in out):
                return out
            return [x for p in out for x in _fit(p, limit)]
    return [piece[i : i + limit] for i in range(0, len(piece), limit)]


def _pack(chunks: list[str], limit: int) -> list[str]:
    """Merge neighbouring short sentences so a request carries as much context as fits."""
    packed: list[str] = []
    for chunk in chunks:
        if packed and len(packed[-1]) + 1 + len(chunk) <= limit:
            packed[-1] = f"{packed[-1]} {chunk}"
        else:
            packed.append(chunk)
    return packed
