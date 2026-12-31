"""Erros em application/problem+json, no mesmo formato da API Go (RFC 9457)."""

from __future__ import annotations

from collections.abc import Iterable, Mapping

from fastapi.responses import JSONResponse

from .contrato import ErroCampo

TIPO_BASE = "https://aipcell/captura/probs/"


def problema(
    status: int,
    tipo: str,
    titulo: str,
    detalhe: str | None = None,
    erros: Iterable[ErroCampo] | None = None,
    headers: Mapping[str, str] | None = None,
) -> JSONResponse:
    corpo: dict[str, object] = {"type": TIPO_BASE + tipo, "title": titulo, "status": status}
    if detalhe:
        corpo["detail"] = detalhe
    if erros is not None:
        corpo["erros"] = [{"campo": e.campo, "codigo": e.codigo} for e in erros]
    return JSONResponse(corpo, status_code=status, media_type="application/problem+json", headers=dict(headers or {}))
