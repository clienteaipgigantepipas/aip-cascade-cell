"""Contrato Pydantic contra os fixtures compartilhados com Go e zod."""

import copy
import json

import pytest

from app import contrato
from app.contrato import Captura, ErrosValidacao, Regras, processar_captura

FIXTURES = contrato._dir_contratos() / "fixtures"
VALIDAS = json.loads((FIXTURES / "capturas_validas.json").read_text(encoding="utf-8"))
INVALIDAS = json.loads((FIXTURES / "capturas_invalidas.json").read_text(encoding="utf-8"))
REGRAS = Regras(hosts_blob_permitidos=VALIDAS["allowed_blob_hosts"])


def _navegar(atual, partes):
    for p in partes:
        atual = atual[int(p)] if isinstance(atual, list) else atual[p]
    return atual


def montar_payload(caso) -> str:
    dado = copy.deepcopy(VALIDAS["bases"][caso["base"]])
    for caminho, valor in caso.get("alterar", {}).items():
        partes = caminho.split(".")
        pai = _navegar(dado, partes[:-1])
        if isinstance(pai, list):
            pai[int(partes[-1])] = valor
        else:
            pai[partes[-1]] = valor
    for caminho in caso.get("remover", []):
        partes = caminho.split(".")
        del _navegar(dado, partes[:-1])[partes[-1]]
    return json.dumps(dado, ensure_ascii=False)


def valor_normalizado(c: Captura, caminho: str):
    atual = c.model_dump(exclude_none=True)
    for p in caminho.split("."):
        if isinstance(atual, list):
            i = int(p)
            atual = atual[i] if i < len(atual) else None
        elif isinstance(atual, dict):
            atual = atual.get(p)
        else:
            return None
    return atual


@pytest.mark.parametrize("caso", VALIDAS["casos"], ids=lambda c: c["nome"])
def test_capturas_validas_sao_aceitas_e_normalizadas(caso):
    # Arrange
    payload = montar_payload(caso)

    # Act
    captura = processar_captura(payload, REGRAS)

    # Assert
    for caminho, esperado in caso.get("esperado", {}).items():
        assert valor_normalizado(captura, caminho) == esperado, caminho


@pytest.mark.parametrize("caso", INVALIDAS["casos"], ids=lambda c: c["nome"])
def test_capturas_invalidas_apontam_o_campo(caso):
    # Arrange
    payload = montar_payload(caso)

    # Act
    with pytest.raises(ErrosValidacao) as exc:
        processar_captura(payload, REGRAS)

    # Assert
    assert caso["campo"] in exc.value.campos


def test_catalogo_tem_as_sete_categorias_na_ordem_das_abas():
    # Arrange
    esperadas = [
        "Fones de Ouvido", "Carregadores & Fontes", "Carregadores Wireless", "Capas & Proteção",
        "Adaptadores & Conectividade", "Acessórios Gerais", "Assistência Técnica (OS Básica)",
    ]

    # Act
    abas = [c["aba"] for c in contrato.CATEGORIAS.values()]

    # Assert
    assert abas == esperadas


def test_captura_expoe_aba_e_foto_principal():
    # Arrange
    payload = montar_payload({"base": "produto"})

    # Act
    c = processar_captura(payload, REGRAS)

    # Assert
    assert c.aba == "Fones de Ouvido"
    assert c.foto_principal == "https://fotos.aipcell.test/captures/3f1c.jpg"


@pytest.mark.parametrize("payload", ["{", "[]", "null", '"texto"'])
def test_json_quebrado_vira_erro_de_raiz(payload):
    # Arrange / Act
    with pytest.raises(ErrosValidacao) as exc:
        processar_captura(payload, REGRAS)

    # Assert
    assert exc.value.erros[0].codigo == "json_invalido"


def test_sem_hosts_configurados_toda_foto_e_recusada():
    # Arrange
    payload = montar_payload({"base": "produto"})

    # Act
    with pytest.raises(ErrosValidacao) as exc:
        processar_captura(payload, Regras())

    # Assert
    assert exc.value.campos == ["fotos.0"]


def test_numero_em_notacao_cientifica_e_recusado():
    # Arrange
    payload = montar_payload({"base": "produto"}).replace('"preco_centavos": 3990', '"preco_centavos": 1e3')

    # Act
    with pytest.raises(ErrosValidacao) as exc:
        processar_captura(payload, REGRAS)

    # Assert
    assert exc.value.campos == ["preco_centavos"]


def test_mensagem_lista_os_campos():
    # Arrange
    erros = ErrosValidacao([contrato.ErroCampo("sku", "obrigatorio"), contrato.ErroCampo("fotos.0", "nao_permitido")])

    # Act
    msg = str(erros)

    # Assert
    assert msg == "captura invalida: sku: obrigatorio; fotos.0: nao_permitido"


@pytest.mark.parametrize(
    ("host", "hosts", "ok"),
    [
        ("fotos.aipcell.test", ["FOTOS.aipcell.test"], True),
        ("a.blob.upstash.io", ["*.blob.upstash.io"], True),
        ("blob.upstash.io", ["*.blob.upstash.io"], False),
        ("evilblob.upstash.io", ["*.blob.upstash.io"], False),
        ("qualquer.com", [" ", ""], False),
    ],
)
def test_host_permitido(host, hosts, ok):
    # Arrange / Act
    obtido = contrato.host_permitido(host, hosts)

    # Assert
    assert obtido is ok


@pytest.mark.parametrize(
    ("url", "hosts", "ok"),
    [
        ("https://fotos.aipcell.test/captures/x/a.jpg", ["fotos.aipcell.test"], True),
        ("https://fotos.aipcell.test/captures/x/a.jpg", None, False),
        ("https://fotos.aipcell.test", ["fotos.aipcell.test"], False),
        ("https://fotos.aipcell.test/captures/", ["fotos.aipcell.test"], False),
        ("https://fotos.aipcell.test/captures/a/", ["fotos.aipcell.test"], False),
        ("https://fotos.aipcell.test/captures/./a.jpg", ["fotos.aipcell.test"], False),
        ("https://fotos.aipcell.test/captures/a.jpg?x", ["fotos.aipcell.test"], False),
    ],
)
def test_url_blob_valida(url, hosts, ok):
    # Arrange / Act
    resultado = contrato.url_blob_valida(url, 512, hosts)
    # Assert
    assert resultado is ok
    assert contrato.PREFIXO_BLOB == "/captures/"
