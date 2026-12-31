import pytest
from PIL import Image

from app.etiqueta import ALTURA, LARGURA, LADO, MARGEM, RETICENCIAS, DadosEtiqueta, ajustar, desenhar_etiqueta, fonte, formatar_preco, quebrar
from app.qr import gerar_qr

from .conftest import ALVO, ler_qr


@pytest.mark.parametrize(
    ("centavos", "texto"),
    [(0, "R$ 0,00"), (5, "R$ 0,05"), (3990, "R$ 39,90"), (100000, "R$ 1.000,00"), (123456789, "R$ 1.234.567,89")],
)
def test_formatar_preco_em_reais(centavos, texto):
    # Arrange / Act
    resultado = formatar_preco(centavos)
    # Assert
    assert resultado == texto


def test_formatar_preco_recusa_negativo():
    # Arrange / Act / Assert
    with pytest.raises(ValueError):
        formatar_preco(-1)


def test_fonte_desenha_acentos_e_simbolos():
    # Arrange
    f = fonte(True, 28)
    sem_glifo = bytes(f.getmask("\u6f22"))
    # Act
    faltando = [ch for ch in "çãõéêáÁÇºª°·…" if bytes(f.getmask(ch)) == sem_glifo]
    # Assert
    assert faltando == []


def test_ajustar_corta_com_reticencias():
    # Arrange
    f = fonte(False, 22)
    # Act
    curto = ajustar("Bancada 1", f, 400)
    longo = ajustar("Prateleira " * 20, f, 200)
    # Assert
    assert curto == "Bancada 1"
    assert longo.endswith(RETICENCIAS)
    assert f.getlength(longo) <= 200


def test_quebrar_em_ate_duas_linhas():
    # Arrange
    f = fonte(True, 34)
    nome = "Carregador Turbo USB-C 30W com cabo de 2 metros e protecao contra superaquecimento"
    # Act
    linhas = quebrar(nome, f, 740, 2)
    # Assert
    assert len(linhas) == 2
    assert linhas[-1].endswith(RETICENCIAS)
    assert all(f.getlength(l) <= 740 for l in linhas)


def test_quebrar_palavra_gigante_por_letra():
    # Arrange
    f = fonte(True, 34)
    # Act
    linhas = quebrar("X" * 200, f, 300, 3)
    # Assert
    assert len(linhas) == 3
    assert all(f.getlength(l) <= 300 for l in linhas)


def test_quebrar_texto_que_cabe_fica_igual():
    # Arrange / Act
    linhas = quebrar("Fone TWS", fonte(True, 34), 740, 2)
    # Assert
    assert linhas == ["Fone TWS"]


def _dados(**alterar) -> DadosEtiqueta:
    base = dict(sku="FON-BT-001", nome="Película 3D iPhone 13 / Tela", categoria="Capas & Proteção",
                preco_centavos=3990, locacao="Prateleira A2 (Fones)")
    base.update(alterar)
    return DadosEtiqueta(**base)


def test_etiqueta_tem_tamanho_fixo_foto_e_qr_legivel():
    # Arrange
    foto = Image.new("RGB", (800, 400), (220, 20, 60))
    qr = gerar_qr(ALVO, "M", LADO)
    # Act
    etiqueta = desenhar_etiqueta(foto, qr, _dados())
    # Assert
    assert etiqueta.size == (LARGURA, ALTURA)
    assert etiqueta.mode == "RGB"
    assert etiqueta.getpixel((MARGEM + LADO // 2, MARGEM + LADO // 2)) == (220, 20, 60)
    assert ler_qr(etiqueta) == [ALVO]


def test_etiqueta_com_textos_longos_nao_quebra():
    # Arrange
    qr = gerar_qr(ALVO, "H", LADO)
    dados = _dados(nome="N" * 120, locacao="L" * 60, preco_centavos=10_000_000, sku="S" * 40)
    # Act
    etiqueta = desenhar_etiqueta(Image.new("RGB", (10, 3000)), qr, dados)
    # Assert
    assert etiqueta.size == (LARGURA, ALTURA)
    assert ler_qr(etiqueta) == [ALVO]


def test_etiqueta_recusa_qr_maior_que_o_espaco():
    # Arrange
    qr = gerar_qr(ALVO, "M", 600)
    # Act / Assert
    with pytest.raises(ValueError):
        desenhar_etiqueta(Image.new("RGB", (10, 10)), qr, _dados())
