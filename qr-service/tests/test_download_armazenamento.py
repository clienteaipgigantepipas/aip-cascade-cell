import asyncio

import httpx
import pytest

from app import armazenamento
from app.armazenamento import ArmazenamentoLocal
from app.download import UrlNaoPermitida, baixar_imagem

from .conftest import HOSTS, jpeg


def test_baixar_recusa_url_fora_do_storage_sem_conectar():
    # Arrange
    chamadas: list[httpx.Request] = []
    cliente = httpx.AsyncClient(transport=httpx.MockTransport(lambda r: chamadas.append(r) or httpx.Response(200)))
    # Act
    with pytest.raises(UrlNaoPermitida):
        asyncio.run(baixar_imagem(cliente, "https://evil.test/captures/a.jpg", HOSTS, 100, 1))
    # Assert
    assert chamadas == []


def test_baixar_devolve_tipo_de_imagem_do_cabecalho():
    # Arrange
    cliente = httpx.AsyncClient(transport=httpx.MockTransport(
        lambda r: httpx.Response(200, content=jpeg(), headers={"content-type": "image/jpeg; q=1"})))
    # Act
    dados, tipo = asyncio.run(baixar_imagem(cliente, "https://fotos.aipcell.test/captures/a.jpg", HOSTS, 10**6, 1))
    # Assert
    assert dados.startswith(b"\xff\xd8\xff")
    assert tipo == "image/jpeg"


def test_armazenamento_nao_deixa_temporario_quando_falha(tmp_path, monkeypatch):
    # Arrange
    loja = ArmazenamentoLocal(tmp_path, "https://fotos.aipcell.test/")

    def falhar(*_):
        raise OSError("disco cheio")

    monkeypatch.setattr(armazenamento.os, "replace", falhar)
    # Act
    with pytest.raises(OSError):
        loja.salvar_png(b"\x89PNG")
    # Assert
    assert [p for p in tmp_path.rglob("*") if p.is_file()] == []


def test_armazenamento_gera_chave_dentro_de_captures(tmp_path):
    # Arrange
    loja = ArmazenamentoLocal(tmp_path, "https://fotos.aipcell.test/")
    # Act
    url = loja.salvar_png(b"\x89PNG")
    # Assert
    assert url.startswith("https://fotos.aipcell.test/captures/") and url.endswith("/qrcode.png")


def test_baixar_corta_resposta_sem_content_length_que_passa_do_limite():
    # Arrange: storage mandando em pedacos, sem Content-Length
    from app.download import DownloadGrandeDemais

    async def pedacos():
        yield b"x" * 600
        yield b"x" * 600

    def responder(_: httpx.Request) -> httpx.Response:
        return httpx.Response(200, content=pedacos())

    cliente = httpx.AsyncClient(transport=httpx.MockTransport(responder))
    # Act / Assert
    with pytest.raises(DownloadGrandeDemais):
        asyncio.run(baixar_imagem(cliente, "https://fotos.aipcell.test/captures/a.jpg", HOSTS, 1000, 1))
