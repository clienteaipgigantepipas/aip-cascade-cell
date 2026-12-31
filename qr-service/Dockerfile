# Servico "qr-service" (Railway): FastAPI + Pillow.
# Contexto de build: RAIZ do repositorio (le contracts/categorias.json, igual ao Go e ao PWA).
#   docker build -f qr-service/Dockerfile .
FROM python:3.13-slim
ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PORT=8090
WORKDIR /srv
# so as dependencias de producao do pyproject (sem pytest/zxing)
COPY qr-service/pyproject.toml /tmp/pyproject.toml
RUN python -c "import tomllib; d = tomllib.load(open('/tmp/pyproject.toml', 'rb')); print('\n'.join(d['project']['dependencies']))" > /tmp/req.txt \
 && pip install -r /tmp/req.txt \
 && rm /tmp/req.txt /tmp/pyproject.toml \
 && useradd --no-create-home --uid 10001 app
# app/contrato.py procura ../../contracts a partir de si: /srv/qr-service/app -> /srv/contracts
COPY contracts/categorias.json /srv/contracts/categorias.json
COPY qr-service/app /srv/qr-service/app
WORKDIR /srv/qr-service
USER 10001
EXPOSE 8090
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD python -c "import os, urllib.request; urllib.request.urlopen('http://127.0.0.1:%s/health' % os.environ.get('PORT', '8090'), timeout=4)" || exit 1
CMD ["sh", "-c", "exec uvicorn app.main:criar_app_do_ambiente --factory --host 0.0.0.0 --port ${PORT}"]
