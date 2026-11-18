"""terex-tts: Russian speech synthesis over HTTP (Silero v4, CPU).

POST /synthesize {text, voice, sample_rate, rate, seed} -> audio/wav
GET  /voices, GET /health, GET /metrics
Long text is split into sentences server-side and joined with short pauses.
"""
import logging
import time
from contextlib import asynccontextmanager

import numpy as np
from fastapi import FastAPI, HTTPException, Response
from pydantic import BaseModel, Field

from . import audio, engine as eng
from .text import split_text

log = logging.getLogger("terex-tts")

MAX_TEXT = 20000
PAUSE_SEC = 0.18


class SynthesizeRequest(BaseModel):
    text: str = Field(min_length=1, max_length=MAX_TEXT)
    voice: str = "xenia"
    sample_rate: int = 48000
    rate: str = "medium"
    seed: int | None = None


@asynccontextmanager
async def lifespan(app: FastAPI):
    app.state.engine = app.state.engine_factory()
    app.state.stats = {"requests": 0, "errors": 0, "audio_seconds": 0.0, "compute_seconds": 0.0}
    log.info("engine ready")
    yield


def create_app(engine_factory=eng.load_engine) -> FastAPI:
    app = FastAPI(title="terex-tts", lifespan=lifespan)
    app.state.engine_factory = engine_factory

    @app.get("/health")
    def health():
        return {"status": "ok"}

    @app.get("/voices")
    def voices():
        return {"voices": list(eng.VOICES), "sample_rates": list(eng.SAMPLE_RATES), "rates": list(eng.RATES)}

    @app.post("/synthesize")
    def synthesize(req: SynthesizeRequest):
        if req.voice not in eng.VOICES:
            raise HTTPException(422, f"unknown voice {req.voice!r}; see /voices")
        if req.sample_rate not in eng.SAMPLE_RATES:
            raise HTTPException(422, f"sample_rate must be one of {eng.SAMPLE_RATES}")
        if req.rate not in eng.RATES:
            raise HTTPException(422, f"rate must be one of {eng.RATES}")
        chunks = split_text(req.text)
        if not chunks:
            raise HTTPException(422, "text is empty")
        started = time.monotonic()
        stats = app.state.stats
        try:
            parts: list[np.ndarray] = []
            for i, chunk in enumerate(chunks):
                if i:
                    parts.append(audio.silence(PAUSE_SEC, req.sample_rate))
                # Same seed for every chunk keeps the voice steady across a long text.
                parts.append(app.state.engine.synthesize(chunk, req.voice, req.sample_rate, req.rate, req.seed))
            samples = np.concatenate(parts)
        except Exception:
            stats["errors"] += 1
            log.exception("synthesis failed")
            raise HTTPException(500, "synthesis failed")
        took = time.monotonic() - started
        duration = len(samples) / req.sample_rate
        stats["requests"] += 1
        stats["audio_seconds"] += duration
        stats["compute_seconds"] += took
        log.info("synthesized chars=%d chunks=%d audio=%.1fs took=%.1fs voice=%s", len(req.text), len(chunks), duration, took, req.voice)
        return Response(
            audio.to_wav(samples, req.sample_rate),
            media_type="audio/wav",
            headers={"X-Duration-Seconds": f"{duration:.3f}", "X-Chunks": str(len(chunks))},
        )

    @app.get("/metrics")
    def metrics():
        s = app.state.stats
        lines = [
            "# TYPE terex_tts_requests_total counter",
            f"terex_tts_requests_total {s['requests']}",
            "# TYPE terex_tts_errors_total counter",
            f"terex_tts_errors_total {s['errors']}",
            "# TYPE terex_tts_audio_seconds_total counter",
            f"terex_tts_audio_seconds_total {s['audio_seconds']:.3f}",
            "# TYPE terex_tts_compute_seconds_total counter",
            f"terex_tts_compute_seconds_total {s['compute_seconds']:.3f}",
        ]
        return Response("\n".join(lines) + "\n", media_type="text/plain; version=0.0.4")

    return app


app = create_app()
