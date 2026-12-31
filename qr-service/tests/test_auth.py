import pytest

from app.auth import ErroAutenticacao, autenticar, extrair_bearer

from .conftest import SEGREDO, USUARIO, token


@pytest.mark.parametrize("papel", ["operador", "tecnico", "admin", ["outro", "tecnico"]])
def test_papeis_validos_passam(papel):
    # Arrange
    cab = f"Bearer {token(papel)}"
    # Act
    usuario = autenticar(cab, SEGREDO)
    # Assert
    assert usuario == USUARIO


@pytest.mark.parametrize(
    ("cabecalho", "detalhe"),
    [
        (None, "missing Authorization header"),
        ("", "missing Authorization header"),
        ("Basic abc", "invalid Authorization header, expected Bearer scheme"),
        ("bearer abc", "invalid Authorization header, expected Bearer scheme"),
        ("Bearer    ", "empty Bearer token"),
    ],
)
def test_cabecalho_ausente_ou_errado(cabecalho, detalhe):
    # Arrange / Act
    with pytest.raises(ErroAutenticacao) as erro:
        extrair_bearer(cabecalho)
    # Assert
    assert (erro.value.status, erro.value.tipo, erro.value.detalhe) == (401, "missing-token", detalhe)


@pytest.mark.parametrize(
    "tok",
    [
        "nao.e.jwt",
        token(segredo=b"outro-segredo-tambem-com-32-bytes-ou-mais"),
        token(exp=1),
        token(exp=None),
        token(sub=None),
        token(algoritmo="HS512"),
    ],
    ids=["lixo", "assinatura", "expirado", "sem-exp", "sem-sub", "hs512"],
)
def test_token_invalido_e_401(tok):
    # Arrange / Act
    with pytest.raises(ErroAutenticacao) as erro:
        autenticar(f"Bearer {tok}", SEGREDO)
    # Assert
    assert (erro.value.status, erro.value.tipo) == (401, "invalid-token")


def test_sub_vazio_e_401():
    # Arrange
    tok = token(sub="")
    # Act
    with pytest.raises(ErroAutenticacao) as erro:
        autenticar(f"Bearer {tok}", SEGREDO)
    # Assert
    assert erro.value.status == 401


@pytest.mark.parametrize("papel", ["operador_estoque", "", None, 7, ["visitante"]])
def test_sem_papel_permitido_e_403(papel):
    # Arrange
    tok = token(papel)
    # Act
    with pytest.raises(ErroAutenticacao) as erro:
        autenticar(f"Bearer {tok}", SEGREDO)
    # Assert
    assert (erro.value.status, erro.value.tipo) == (403, "forbidden")


def test_segredo_curto_e_erro_de_configuracao():
    # Arrange / Act / Assert
    with pytest.raises(ValueError):
        autenticar("Bearer x", b"curto")
