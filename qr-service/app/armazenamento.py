"""Grava o PNG do QR num diretorio servido em QR_PUBLIC_BASE_URL (modo local/dev).

Em producao o PWA envia o PNG pelo mesmo /api/upload (Upstash Blob) das fotos,
como no AIP-CASCADE; este backend existe para o fluxo sem Vercel.
"""

from __future__ import annotations

import os
import tempfile
import uuid
from pathlib import Path

from .contrato import PREFIXO_BLOB

NOME_ARQUIVO = "qrcode.png"


def chave_nova() -> str:
    return f"{PREFIXO_BLOB.strip('/')}/{uuid.uuid4()}/{NOME_ARQUIVO}"


class ArmazenamentoLocal:
    def __init__(self, diretorio: Path, base_url: str):
        self.diretorio = Path(diretorio)
        self.base_url = base_url.rstrip("/")

    def url_publica(self, chave: str) -> str:
        return f"{self.base_url}/{chave}"

    def salvar_png(self, dados: bytes) -> str:
        chave = chave_nova()
        destino = self.diretorio / Path(*chave.split("/"))
        destino.parent.mkdir(parents=True, exist_ok=True)
        fd, temporario = tempfile.mkstemp(dir=destino.parent, prefix=".upload-", suffix=".tmp")
        try:
            with os.fdopen(fd, "wb") as arquivo:
                arquivo.write(dados)
                arquivo.flush()
                os.fsync(arquivo.fileno())
            os.replace(temporario, destino)
        except BaseException:
            Path(temporario).unlink(missing_ok=True)
            raise
        return self.url_publica(chave)
