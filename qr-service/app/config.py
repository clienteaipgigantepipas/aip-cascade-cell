"""Configuracao do qr-service lida do ambiente e validada na subida."""

from __future__ import annotations

import os
import re
from collections.abc import Mapping
from dataclasses import dataclass
from pathlib import Path

from .auth import MIN_SEGREDO_BYTES
from .contrato import LIMITES, PREFIXO_BLOB, url_blob_valida
from .cors import OrigemInvalida, parse_origens

_HOST = re.compile(r"[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*")


class ConfiguracaoInvalida(ValueError):
    pass


def parse_hosts(valor: str) -> tuple[str, ...]:
    """ALLOWED_BLOB_HOSTS: hosts exatos ou "*.sufixo" (o sufixo precisa ter um ponto)."""
    hosts: dict[str, None] = {}
    for item in valor.split(","):
        h = item.strip().lower()
        if not h:
            continue
        sufixo = h[2:] if h.startswith("*.") else None
        alvo = sufixo if sufixo is not None else h
        if not _HOST.fullmatch(alvo) or (sufixo is not None and "." not in sufixo):
            raise ConfiguracaoInvalida(f"host invalido em ALLOWED_BLOB_HOSTS: {item.strip()!r}")
        hosts.setdefault(h, None)
    return tuple(hosts)


@dataclass(frozen=True)
class Configuracao:
    jwt_secret: bytes
    cors_origens: tuple[str, ...] = ()
    hosts_blob: tuple[str, ...] = ()
    armazenamento_dir: Path | None = None
    armazenamento_base_url: str | None = None
    requisicoes_por_minuto: float = 120.0
    timeout_download_s: float = 5.0

    def __post_init__(self) -> None:
        if len(self.jwt_secret) < MIN_SEGREDO_BYTES:
            raise ConfiguracaoInvalida("JWT_SECRET precisa ter pelo menos 32 bytes")
        if (self.armazenamento_dir is None) != (self.armazenamento_base_url is None):
            raise ConfiguracaoInvalida("QR_STORAGE_DIR e QR_PUBLIC_BASE_URL vao juntos")
        if self.armazenamento_base_url is not None:
            exemplo = self.armazenamento_base_url.rstrip("/") + PREFIXO_BLOB + "00000000/qrcode.png"
            if not url_blob_valida(exemplo, LIMITES["url_max"], list(self.hosts_blob)):
                raise ConfiguracaoInvalida(
                    "QR_PUBLIC_BASE_URL precisa ser https://<host de ALLOWED_BLOB_HOSTS> sem caminho")
        if self.requisicoes_por_minuto <= 0 or self.timeout_download_s <= 0:
            raise ConfiguracaoInvalida("limites precisam ser positivos")

    @classmethod
    def do_ambiente(cls, env: Mapping[str, str] = os.environ) -> Configuracao:
        try:
            origens = parse_origens(env.get("CORS_ALLOWED_ORIGINS", ""))
        except OrigemInvalida as exc:
            raise ConfiguracaoInvalida(f"CORS_ALLOWED_ORIGINS invalido: {exc}") from None
        diretorio = env.get("QR_STORAGE_DIR") or None
        try:
            por_minuto = float(env.get("QR_RATE_LIMIT_PER_MINUTE", "120"))
            timeout = float(env.get("QR_DOWNLOAD_TIMEOUT_SECONDS", "5"))
        except ValueError:
            raise ConfiguracaoInvalida("QR_RATE_LIMIT_PER_MINUTE e QR_DOWNLOAD_TIMEOUT_SECONDS sao numeros") from None
        return cls(
            jwt_secret=env.get("JWT_SECRET", "").encode("utf-8"),
            cors_origens=origens,
            hosts_blob=parse_hosts(env.get("ALLOWED_BLOB_HOSTS", "")),
            armazenamento_dir=Path(diretorio) if diretorio else None,
            armazenamento_base_url=env.get("QR_PUBLIC_BASE_URL") or None,
            requisicoes_por_minuto=por_minuto,
            timeout_download_s=timeout,
        )
