"""Speech engines. `SileroEngine` is the real one; `FakeEngine` keeps tests and local runs light."""
import os
import threading
from typing import Protocol

import numpy as np

SAMPLE_RATES = (8000, 24000, 48000)
# Silero v5 ru speakers (v4 has the same names plus "random").
VOICES = ("aidar", "baya", "eugene", "kseniya", "xenia")
RATES = ("x-slow", "slow", "medium", "fast", "x-fast")


class Engine(Protocol):
    def synthesize(self, text: str, voice: str, sample_rate: int, rate: str, seed: int | None) -> np.ndarray:
        """Return mono float32 samples in [-1, 1] for one chunk of text."""


class FakeEngine:
    """Deterministic tone whose length follows the text, for tests and `TTS_ENGINE=fake`."""

    def synthesize(self, text: str, voice: str, sample_rate: int, rate: str, seed: int | None) -> np.ndarray:
        seconds = max(0.2, len(text) / 15.0)
        t = np.arange(int(seconds * sample_rate)) / sample_rate
        return (0.2 * np.sin(2 * np.pi * 220 * t)).astype(np.float32)


class SileroEngine:
    def __init__(self, model_path: str, language_dir: str = "tts_models") -> None:
        import torch

        torch.set_num_threads(int(os.getenv("TTS_THREADS", "2")))
        self._torch = torch
        importer = torch.package.PackageImporter(model_path)
        self._model = importer.load_pickle(language_dir, "model")
        self._model.to(torch.device("cpu"))
        # The model is not thread-safe; one synthesis at a time is also what the node's RAM allows.
        self._lock = threading.Lock()

    def synthesize(self, text: str, voice: str, sample_rate: int, rate: str, seed: int | None) -> np.ndarray:
        with self._lock:
            if seed is not None:
                self._torch.manual_seed(seed)
            kwargs = dict(speaker=voice, sample_rate=sample_rate)
            if rate != "medium":
                ssml = f'<speak><prosody rate="{rate}">{_escape(text)}</prosody></speak>'
                audio = self._model.apply_tts(ssml_text=ssml, **kwargs)
            else:
                audio = self._model.apply_tts(text=text, put_accent=True, put_yo=True, **kwargs)
        return audio.detach().cpu().numpy().astype(np.float32)


def _escape(text: str) -> str:
    return text.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def load_engine() -> Engine:
    kind = os.getenv("TTS_ENGINE", "silero")
    if kind == "fake":
        return FakeEngine()
    return SileroEngine(os.getenv("SILERO_MODEL", "/opt/silero/v5_ru.pt"))
