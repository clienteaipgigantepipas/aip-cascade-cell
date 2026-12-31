import pytest
from fastapi import FastAPI
from fastapi.testclient import TestClient

from app.cors import CABECALHOS, METODOS, MiddlewareCORS, OrigemInvalida, origem_canonica, parse_origens

PERMITIDA = "https://balcao.aipcell.test"


@pytest.mark.parametrize(
    ("valor", "esperado"),
    [
        ("https://Balcao.AIPCell.test", "https://balcao.aipcell.test"),
        ("https://balcao.aipcell.test:8443", "https://balcao.aipcell.test:8443"),
        ("http://localhost:3000", "http://localhost:3000"),
        ("http://127.0.0.1:3000", "http://127.0.0.1:3000"),
        ("http://[::1]:3000", "http://[::1]:3000"),
    ],
)
def test_origem_canonica_aceita(valor, esperado):
    # Arrange / Act
    origem = origem_canonica(valor, False)
    # Assert
    assert origem == esperado


@pytest.mark.parametrize(
    "valor",
    [
        "", "*", "https://*.aipcell.test", "http://balcao.aipcell.test", "https://balcao.aipcell.test/app",
        "https://balcao.aipcell.test?x=1", "https://balcao.aipcell.test#x", "https://user@balcao.aipcell.test",
        "https://balcao.aipcell.test:porta", "ftp://balcao.aipcell.test", "balcao.aipcell.test",
        "https://balcao.aipcell.test/",
    ],
)
def test_origem_canonica_recusa(valor):
    # Arrange / Act / Assert
    with pytest.raises(OrigemInvalida):
        origem_canonica(valor, False)


def test_parse_origens_aceita_barra_final_e_remove_repetidas():
    # Arrange / Act
    origens = parse_origens(" https://balcao.aipcell.test/ , https://BALCAO.aipcell.test,http://localhost:3000")
    # Assert
    assert origens == ("https://balcao.aipcell.test", "http://localhost:3000")
    assert parse_origens("  ") == ()


@pytest.mark.parametrize("valor", ["*", "https://a.test,*", "http://loja.aipcell.test"])
def test_parse_origens_recusa_curinga_e_http_publico(valor):
    # Arrange / Act / Assert
    with pytest.raises(OrigemInvalida):
        parse_origens(valor)


@pytest.fixture
def cliente() -> TestClient:
    app = FastAPI()
    app.add_middleware(MiddlewareCORS, origens=(PERMITIDA,))

    @app.get("/x")
    async def x() -> dict[str, bool]:
        return {"ok": True}

    return TestClient(app)


def test_preflight_permitido(cliente):
    # Arrange
    cab = {"Origin": PERMITIDA, "Access-Control-Request-Method": "POST"}
    # Act
    r = cliente.options("/x", headers=cab)
    # Assert
    assert r.status_code == 204
    assert r.headers["access-control-allow-origin"] == PERMITIDA
    assert r.headers["access-control-allow-methods"] == METODOS
    assert r.headers["access-control-allow-headers"] == CABECALHOS
    assert r.headers["access-control-max-age"] == "600"
    assert "Origin" in r.headers["vary"]


def test_preflight_de_origem_nao_permitida_e_recusado(cliente):
    # Arrange / Act
    r = cliente.options("/x", headers={"Origin": "https://evil.test"})
    # Assert
    assert r.status_code == 403
    assert "access-control-allow-origin" not in r.headers


def test_requisicao_permitida_recebe_cabecalhos(cliente):
    # Arrange / Act
    r = cliente.get("/x", headers={"Origin": PERMITIDA})
    # Assert
    assert r.status_code == 200
    assert r.headers["access-control-allow-origin"] == PERMITIDA
    assert "Origin" in r.headers["vary"]


@pytest.mark.parametrize("origem", [None, "https://evil.test", "nao e origem", "*"])
def test_requisicao_sem_origem_valida_passa_sem_cabecalhos(cliente, origem):
    # Arrange
    cab = {"Origin": origem} if origem else {}
    # Act
    r = cliente.get("/x", headers=cab)
    # Assert
    assert r.status_code == 200
    assert "access-control-allow-origin" not in r.headers
