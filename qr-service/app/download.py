"""Baixa a 1a foto do storage: so https, so hosts da allowlist, sem seguir redirect."""

from __future__ import annotations

from collections.abc import Sequence

import httpx

from .contrato import LIMITES, url_blob_valida


class UrlNaoPermitida(ValueError):
    pass


class DownloadGrandeDemais(ValueError):
    pass


class DownloadFalhou(RuntimeError):
    pass


async def baixar_imagem(
    cliente: httpx.AsyncClient, url: str, hosts: Sequence[str], max_bytes: int, timeout_s: float
) -> tuple[bytes, str | None]:
    """Devolve os bytes e o Content-Type, quando ele e image/*."""
    if not url_blob_valida(url, LIMITES["url_max"], list(hosts)):
        raise UrlNaoPermitida(url)
    try:
        async with cliente.stream("GET", url, follow_redirects=False, timeout=timeout_s) as resposta:
            if resposta.status_code != 200:
                raise DownloadFalhou(f"storage respondeu {resposta.status_code}")
            tamanho = resposta.headers.get("content-length")
            if tamanho is not None and tamanho.isdigit() and int(tamanho) > max_bytes:
                raise DownloadGrandeDemais(tamanho)
            dados = bytearray()
            async for pedaco in resposta.aiter_bytes():
                dados += pedaco
                if len(dados) > max_bytes:
                    raise DownloadGrandeDemais(str(len(dados)))
            tipo = resposta.headers.get("content-type", "").split(";")[0].strip().lower()
            return bytes(dados), (tipo if tipo.startswith("image/") else None)
    except httpx.HTTPError as exc:
        raise DownloadFalhou(type(exc).__name__) from exc
