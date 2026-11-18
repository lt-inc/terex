# Silero v4 (ru) on CPU. The weights are baked into the image so the pod never needs the internet.
FROM python:3.12-slim-bookworm
ENV PYTHONUNBUFFERED=1 PIP_NO_CACHE_DIR=1 HOME=/tmp TORCH_HOME=/tmp/torch
WORKDIR /srv

COPY requirements.txt .
RUN pip install --extra-index-url https://download.pytorch.org/whl/cpu torch==2.5.1+cpu \
 && pip install -r requirements.txt

ARG SILERO_URL=https://models.silero.ai/models/tts/ru/v4_ru.pt
ADD ${SILERO_URL} /opt/silero/v4_ru.pt
RUN chmod 0444 /opt/silero/v4_ru.pt

COPY app ./app
USER 65532:65532
ENV SILERO_MODEL=/opt/silero/v4_ru.pt TTS_THREADS=2
EXPOSE 8000
CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000", "--workers", "1"]
