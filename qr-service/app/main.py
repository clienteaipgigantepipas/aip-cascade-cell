"""qr-service: POST /qr/generate gera o QR Code (ou a etiqueta) a partir da 1a imagem.

Subir: uvicorn app.main:criar_app_do_ambiente --factory --port 8090
"""

from __future__ import annotations

import hashlib
import logging
import time
from collections.abc import Callable

import httpx
from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse, Response
from starlette.concurrency import run_in_threadpool
from starlette.exceptions import HTTPException
from starlette.formparsers import MultiPartException

from .armazenamento import ArmazenamentoLocal
from .auth import PAPEIS_VALIDOS, ErroAutenticacao, autenticar
from .campos import PedidoQR, ler_pedido
from .config import Configuracao
from .contrato import CATEGORIAS, ErroCampo, ErrosValidacao
from .cors import MiddlewareCORS
from .download import DownloadFalhou, DownloadGrandeDemais, UrlNaoPermitida, baixar_imagem
from .etiqueta import LADO, DadosEtiqueta, desenhar_etiqueta
from .imagem import MAX_IMAGEM_BYTES, ImagemInvalida, carregar_imagem, png_bytes
from .limite_taxa import LimitadorTaxa
from .problemas import problema
from .qr import gerar_qr

log = logging.getLogger("qr-service")

LADO_QR_ONLY = 600
LIMITE_CORPO = MAX_IMAGEM_BYTES + 32 * 1024
MAX_CAMPO_TEXTO = 16 * 1024
MAX_CAMPOS = 16
TIPOS_CORPO = ("multipart/form-data", "application/x-www-form-urlencoded")
CODIGO_IMAGEM = {"grande_demais": "tamanho", "corrompida": "invalido"}


class CorpoGrandeDemais(Exception):
    pass


async def _ler_corpo(request: Request, limite: int) -> bytes:
    corpo = bytearray()
    async for pedaco in request.stream():
        corpo += pedaco
        if len(corpo) > limite:
            raise CorpoGrandeDemais()
    return bytes(corpo)


def gerar_png(dados: bytes, declarado: str | None, pedido: PedidoQR) -> bytes:
    """Trabalho de CPU: roda fora do event loop."""
    foto = carregar_imagem(dados, declarado)
    if pedido.mode == "qr_only":
        return png_bytes(gerar_qr(pedido.target_url, pedido.ecc, LADO_QR_ONLY))
    qr = gerar_qr(pedido.target_url, pedido.ecc, LADO)
    dados_etiqueta = DadosEtiqueta(
        sku=pedido.sku, nome=pedido.nome, categoria=CATEGORIAS[pedido.categoria]["aba"],
        preco_centavos=pedido.preco_centavos, locacao=pedido.locacao,
    )
    return png_bytes(desenhar_etiqueta(foto, qr, dados_etiqueta))


def criar_app(
    config: Configuracao,
    *,
    transporte: httpx.AsyncBaseTransport | None = None,
    relogio: Callable[[], float] = time.monotonic,
) -> FastAPI:
    app = FastAPI(title="AIP-CASCADE-CELL qr-service", version="0.2.0",
                  docs_url=None, redoc_url=None, openapi_url=None)
    app.add_middleware(MiddlewareCORS, origens=config.cors_origens)
    limitador = LimitadorTaxa(config.requisicoes_por_minuto, relogio)
    armazenamento = (ArmazenamentoLocal(config.armazenamento_dir, config.armazenamento_base_url)
                     if config.armazenamento_dir is not None and config.armazenamento_base_url is not None else None)
    cliente = httpx.AsyncClient(transport=transporte, trust_env=False, follow_redirects=False)
    app.state.cliente_http = cliente
    app.router.add_event_handler("shutdown", cliente.aclose)

    @app.exception_handler(Exception)
    async def erro_inesperado(_: Request, exc: Exception) -> JSONResponse:
        log.exception("erro inesperado no qr-service", exc_info=exc)
        return problema(500, "qr-internal-error", "Internal Server Error", "generating QR code")

    @app.get("/health")
    async def health() -> dict[str, str]:
        return {"status": "ok"}

    @app.post("/qr/generate")
    async def gerar(request: Request) -> Response:
        try:
            usuario = autenticar(request.headers.get("authorization"), config.jwt_secret, PAPEIS_VALIDOS)
        except ErroAutenticacao as exc:
            titulo = "Forbidden" if exc.status == 403 else "Unauthorized"
            return problema(exc.status, exc.tipo, titulo, exc.detalhe)
        if not limitador.permitir(usuario):
            return problema(429, "rate-limited", "Too Many Requests", "too many QR requests",
                            headers={"Retry-After": "60"})

        tipo_corpo = request.headers.get("content-type", "").split(";")[0].strip().lower()
        if tipo_corpo not in TIPOS_CORPO:
            return problema(415, "qr-unsupported-media-type", "Unsupported Media Type",
                            "body must be multipart/form-data or application/x-www-form-urlencoded")
        declarado = request.headers.get("content-length")
        if declarado is not None and (not declarado.isdigit() or int(declarado) > LIMITE_CORPO):
            return problema(413, "request-too-large", "Content Too Large", "QR request exceeds 2 MiB")
        try:
            corpo = await _ler_corpo(request, LIMITE_CORPO)
        except CorpoGrandeDemais:
            return problema(413, "request-too-large", "Content Too Large", "QR request exceeds 2 MiB")

        async def reproduzir() -> dict[str, object]:
            return {"type": "http.request", "body": corpo, "more_body": False}

        try:
            form = await Request(request.scope, reproduzir).form(
                max_files=1, max_fields=MAX_CAMPOS, max_part_size=MAX_CAMPO_TEXTO)
        except MultiPartException as exc:
            return problema(400, "qr-invalid-request", "Bad Request", exc.message)
        except HTTPException as exc:  # o Starlette embrulha o MultiPartException quando ha app no scope
            return problema(400, "qr-invalid-request", "Bad Request", str(exc.detail))
        try:
            try:
                pedido = ler_pedido(form, request.query_params, config.hosts_blob)
            except ErrosValidacao as exc:
                return problema(400, "qr-invalid-request", "Bad Request", "invalid QR request", erros=exc.erros)

            if pedido.imagem is not None:
                dados = await pedido.imagem.read(MAX_IMAGEM_BYTES + 1)
                tipo = pedido.imagem.content_type
            else:
                assert pedido.imagem_url is not None
                try:
                    dados, tipo = await baixar_imagem(cliente, pedido.imagem_url, config.hosts_blob,
                                                      MAX_IMAGEM_BYTES, config.timeout_download_s)
                except UrlNaoPermitida:  # ler_pedido ja recusa; defesa em profundidade
                    return problema(400, "qr-invalid-request", "Bad Request", "imagem_url is not allowed")
                except DownloadGrandeDemais:
                    return problema(413, "qr-image-too-large", "Content Too Large", "image exceeds 2 MiB")
                except DownloadFalhou as exc:
                    return problema(502, "qr-image-download-failed", "Bad Gateway", str(exc))
            if len(dados) > MAX_IMAGEM_BYTES:
                return problema(413, "qr-image-too-large", "Content Too Large", "image exceeds 2 MiB")
        finally:
            await form.close()

        try:
            png = await run_in_threadpool(gerar_png, dados, tipo, pedido)
        except ImagemInvalida as exc:
            if exc.codigo == "tipo":
                return problema(415, "qr-unsupported-media-type", "Unsupported Media Type", exc.detalhe)
            campo = "imagem" if pedido.imagem is not None else "imagem_url"
            return problema(400, "qr-invalid-image", "Bad Request", exc.detalhe,
                            erros=[ErroCampo(campo, CODIGO_IMAGEM.get(exc.codigo, "invalido"))])

        if pedido.armazenar:
            if armazenamento is None:
                return problema(503, "qr-storage-unavailable", "Service Unavailable",
                                "QR storage is not configured; upload the PNG through /api/upload")
            url = await run_in_threadpool(armazenamento.salvar_png, png)
            return JSONResponse({
                "qr_code_url": url, "mode": pedido.mode, "ecc": pedido.ecc,
                "sha256": hashlib.sha256(png).hexdigest(), "bytes": len(png),
            }, status_code=201)
        return Response(content=png, media_type="image/png", headers={"Cache-Control": "no-store"})

    return app


def criar_app_do_ambiente() -> FastAPI:
    return criar_app(Configuracao.do_ambiente())
