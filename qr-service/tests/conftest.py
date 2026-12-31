"""Auxiliares dos testes do qr-service: tokens, imagens reais e leitor de QR."""

from __future__ import annotations

import time
import warnings
from collections.abc import Callable
from io import BytesIO

import jwt
import jwt.warnings
import pytest
import zxingcpp
from fastapi.testclient import TestClient
from PIL import Image

from app.config import Configuracao
from app.main import criar_app

SEGREDO = b"segredo-de-teste-com-mais-de-32-bytes!!"
HOSTS = ("fotos.aipcell.test", "*.blob.upstash.io")
USUARIO = "6b1f8f6e-2a4d-4c3b-9f1e-0a2b3c4d5e6f"
FOTO_URL = "https://fotos.aipcell.test/captures/3f1c/foto-1.jpg"
ALVO = "https://loja.aipcell.test/item/FON-BT-001"


def token(role: object = "operador", segredo: bytes = SEGREDO, algoritmo: str = "HS256", **extra: object) -> str:
    claims: dict[str, object] = {"sub": USUARIO, "role": role, "iat": int(time.time()), "exp": int(time.time()) + 600}
    claims.update(extra)
    claims = {k: v for k, v in claims.items() if v is not None}
    with warnings.catch_warnings():
        # HS512 com a chave de 39 bytes so serve para provar que o algoritmo e recusado.
        warnings.simplefilter("ignore", jwt.warnings.InsecureKeyLengthWarning)
        return jwt.encode(claims, segredo, algorithm=algoritmo)


def auth(role: object = "operador") -> dict[str, str]:
    return {"Authorization": f"Bearer {token(role)}"}


def jpeg(largura: int = 640, altura: int = 480, cor=(200, 30, 30), orientacao: int | None = None) -> bytes:
    im = Image.new("RGB", (largura, altura), cor)
    buf = BytesIO()
    if orientacao is None:
        im.save(buf, "JPEG", quality=90)
    else:
        exif = Image.Exif()
        exif[0x0112] = orientacao
        im.save(buf, "JPEG", quality=90, exif=exif)
    return buf.getvalue()


def png(im: Image.Image) -> bytes:
    buf = BytesIO()
    im.save(buf, "PNG")
    return buf.getvalue()


def ler_qr(dados_ou_imagem: bytes | Image.Image) -> list[str]:
    im = dados_ou_imagem if isinstance(dados_ou_imagem, Image.Image) else Image.open(BytesIO(dados_ou_imagem))
    return [b.text for b in zxingcpp.read_barcodes(im.convert("L"))]


def campos(**alterar: str | None) -> dict[str, str]:
    base: dict[str, str | None] = {
        "sku": "FON-BT-001",
        "nome": "Fone Bluetooth TWS Pro",
        "categoria": "fones",
        "preco_centavos": "3990",
        "locacao": "Prateleira A2 (Fones)",
        "target_url": ALVO,
    }
    base.update(alterar)
    return {k: v for k, v in base.items() if v is not None}


@pytest.fixture
def config() -> Configuracao:
    return Configuracao(jwt_secret=SEGREDO, cors_origens=("https://balcao.aipcell.test",), hosts_blob=HOSTS)


@pytest.fixture
def cliente_com(config: Configuracao) -> Callable[..., TestClient]:
    abertos: list[TestClient] = []

    def fabricar(cfg: Configuracao | None = None, **kwargs) -> TestClient:
        c = TestClient(criar_app(cfg or config, **kwargs), raise_server_exceptions=False)
        c.__enter__()
        abertos.append(c)
        return c

    yield fabricar
    for c in abertos:
        c.__exit__(None, None, None)


@pytest.fixture
def cliente(cliente_com) -> TestClient:
    return cliente_com()
