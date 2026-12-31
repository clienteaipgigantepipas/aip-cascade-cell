"""JWT HS256 emitido pelo cmd/mint-token; mesmas regras do middleware Go."""

from __future__ import annotations

from collections.abc import Iterable

import jwt

PAPEIS_VALIDOS = frozenset({"operador", "tecnico", "admin"})
MIN_SEGREDO_BYTES = 32


class ErroAutenticacao(Exception):
    def __init__(self, status: int, tipo: str, detalhe: str):
        super().__init__(detalhe)
        self.status = status
        self.tipo = tipo
        self.detalhe = detalhe


def extrair_bearer(cabecalho: str | None) -> str:
    if not cabecalho:
        raise ErroAutenticacao(401, "missing-token", "missing Authorization header")
    prefixo = "Bearer "
    if not cabecalho.startswith(prefixo):
        raise ErroAutenticacao(401, "missing-token", "invalid Authorization header, expected Bearer scheme")
    token = cabecalho[len(prefixo):].strip()
    if not token:
        raise ErroAutenticacao(401, "missing-token", "empty Bearer token")
    return token


def _papeis(valor: object) -> list[str]:
    if isinstance(valor, str):
        return [valor] if valor else []
    if isinstance(valor, list):
        return [v for v in valor if isinstance(v, str) and v]
    return []


def autenticar(cabecalho: str | None, segredo: bytes, exigidos: Iterable[str] = PAPEIS_VALIDOS) -> str:
    """Devolve o `sub` do token. 401 para token ausente/invalido, 403 sem papel."""
    if len(segredo) < MIN_SEGREDO_BYTES:
        raise ValueError("JWT_SECRET precisa ter pelo menos 32 bytes")
    token = extrair_bearer(cabecalho)
    try:
        claims = jwt.decode(token, segredo, algorithms=["HS256"], options={"require": ["exp", "sub"]})
    except jwt.PyJWTError:
        raise ErroAutenticacao(401, "invalid-token", "invalid or expired token") from None
    sub = claims.get("sub")
    if not isinstance(sub, str) or not sub:
        raise ErroAutenticacao(401, "invalid-token", "missing or invalid subject claim")
    exigidos = list(exigidos)
    if not any(p in exigidos for p in _papeis(claims.get("role"))):
        raise ErroAutenticacao(403, "forbidden", "missing required role: " + " or ".join(exigidos))
    return sub
