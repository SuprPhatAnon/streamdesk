FROM python:3.12-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 HOME=/tmp OMP_NUM_THREADS=2
RUN pip install --no-cache-dir 'piper-tts[http]==1.8.0'
WORKDIR /voices
RUN python -m piper.download_voices en_US-amy-medium
RUN python -c "import urllib.request; urllib.request.urlretrieve('https://huggingface.co/rhasspy/piper-voices/resolve/main/en/en_US/amy/medium/MODEL_CARD','MODEL_CARD')"
USER 10001:10001
ENTRYPOINT ["python", "-m", "piper.http_server"]
CMD ["-m", "en_US-amy-medium", "--data-dir", "/voices", "--host", "127.0.0.1", "--port", "8098"]
