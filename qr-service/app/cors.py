"""CORS so para origens HTTPS exatas (HTTP apenas em localhost), igual ao gateway Go."""

from __future__ import annotations

import ipaddress
from collections.abc import Iterable
from urllib.parse import urlsplit

from starlette.datastructures import Headers, MutableHeaders
from starlette.responses import PlainTextResponse, Response
from starlette.types import ASGIApp, Message, Receive, Scope, Send

METODOS = "GET, POST, OPTIONS"
CABECALHOS = "Authorization, Content-Type"
MAX_AGE = "600"


class OrigemInvalida(ValueError):
    pass


def _eh_localhost(host: str) -> bool:
    if host.lower() == "localhost":
        return True
    try:
        return ipaddress.ip_address(host).is_loopback
    except ValueError:
        return False


def origem_canonica(valor: str, permitir_barra_final: bool) -> str:
    if not valor or "?" in valor or "#" in valor:
        raise OrigemInvalida(valor)
    try:
        partes = urlsplit(valor)
        partes.port  # valida a porta
    except ValueError:
        raise OrigemInvalida(valor) from None
    netloc = partes.netloc
    if not netloc or "@" in netloc or any(c in netloc for c in "*/ \t\r\n"):
        raise OrigemInvalida(valor)
    if partes.path and not (permitir_barra_final and partes.path == "/"):
        raise OrigemInvalida(valor)
    esquema = partes.scheme.lower()
    if esquema != "https" and not (esquema == "http" and _eh_localhost(partes.hostname or "")):
        raise OrigemInvalida("origin must use HTTPS (HTTP is allowed only for localhost)")
    return f"{esquema}://{netloc.lower()}"


def parse_origens(valor: str) -> tuple[str, ...]:
    """CORS_ALLOWED_ORIGINS separado por virgula. Vazio = nenhuma origem."""
    if not valor.strip():
        return ()
    vistas: dict[str, None] = {}
    for item in valor.split(","):
        vistas.setdefault(origem_canonica(item.strip(), True), None)
    return tuple(vistas)


class MiddlewareCORS:
    def __init__(self, app: ASGIApp, origens: Iterable[str] = ()):
        self.app = app
        self.permitidas = frozenset(origens)

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        if scope["type"] != "http":
            await self.app(scope, receive, send)
            return
        pedida = Headers(scope=scope).get("origin")
        try:
            origem = origem_canonica(pedida, False) if pedida else None
        except OrigemInvalida:
            origem = None
        if origem is None:
            await self.app(scope, receive, send)
            return
        metodo = scope["method"]
        if origem not in self.permitidas:
            if metodo == "OPTIONS":
                await PlainTextResponse("Forbidden", status_code=403)(scope, receive, send)
            else:
                await self.app(scope, receive, send)
            return
        if metodo == "OPTIONS":
            resposta = Response(status_code=204, headers={
                "Access-Control-Allow-Origin": origem,
                "Vary": "Origin",
                "Access-Control-Allow-Methods": METODOS,
                "Access-Control-Allow-Headers": CABECALHOS,
                "Access-Control-Max-Age": MAX_AGE,
            })
            await resposta(scope, receive, send)
            return

        async def enviar(mensagem: Message) -> None:
            if mensagem["type"] == "http.response.start":
                h = MutableHeaders(scope=mensagem)
                h["Access-Control-Allow-Origin"] = origem
                h.add_vary_header("Origin")
            await send(mensagem)

        await self.app(scope, receive, enviar)
