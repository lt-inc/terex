import io
import wave

import pytest
from fastapi.testclient import TestClient

from app.engine import FakeEngine
from app.main import create_app
from app.text import split_text


def test_split_keeps_sentences_and_limit():
    text = "Первое предложение. Второе, подлиннее, с запятой! А третье? " * 30
    chunks = split_text(text, limit=120)
    assert all(len(c) <= 120 for c in chunks)
    assert " ".join(chunks).replace("  ", " ") == " ".join(text.split())


def test_split_never_cuts_inside_a_word():
    words = ["слово"] * 200
    chunks = split_text(" ".join(words), limit=50)
    assert all(c.split() == ["слово"] * len(c.split()) for c in chunks)


def test_split_hard_cuts_oversized_word():
    chunks = split_text("а" * 250, limit=100)
    assert [len(c) for c in chunks] == [100, 100, 50]


def test_split_empty():
    assert split_text("  \n ") == []


@pytest.fixture
def client():
    with TestClient(create_app(FakeEngine)) as c:
        yield c


def test_health_and_voices(client):
    assert client.get("/health").json() == {"status": "ok"}
    assert "xenia" in client.get("/voices").json()["voices"]


def test_synthesize_returns_wav(client):
    r = client.post("/synthesize", json={"text": "Привет, мир.", "voice": "aidar", "sample_rate": 24000})
    assert r.status_code == 200
    assert r.headers["content-type"] == "audio/wav"
    with wave.open(io.BytesIO(r.content)) as w:
        assert w.getframerate() == 24000 and w.getnchannels() == 1
        assert w.getnframes() / 24000 == pytest.approx(float(r.headers["x-duration-seconds"]), abs=0.01)


def test_long_text_is_chunked_with_pauses(client):
    short = client.post("/synthesize", json={"text": "Коротко."}).headers
    long_text = "Это длинное предложение для проверки. " * 60
    r = client.post("/synthesize", json={"text": long_text})
    assert int(r.headers["x-chunks"]) > 1
    assert float(r.headers["x-duration-seconds"]) > float(short["x-duration-seconds"])


@pytest.mark.parametrize("body", [
    {"text": "x", "voice": "nobody"},
    {"text": "x", "sample_rate": 44100},
    {"text": "x", "rate": "warp"},
    {"text": ""},
])
def test_validation(client, body):
    assert client.post("/synthesize", json=body).status_code == 422


def test_metrics_count_requests(client):
    client.post("/synthesize", json={"text": "Привет."})
    assert "terex_tts_requests_total 1" in client.get("/metrics").text
