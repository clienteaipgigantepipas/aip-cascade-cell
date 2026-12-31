import pytest

from app.qr import BORDA_MODULOS, gerar_qr

from .conftest import ler_qr

URL = "https://fotos.aipcell.test/captures/3f1c/foto-1.jpg"


@pytest.mark.parametrize("correcao", ["M", "H"])
def test_qr_e_legivel_e_aponta_para_a_url(correcao):
    # Arrange / Act
    im = gerar_qr(URL, correcao, 600)
    # Assert
    assert ler_qr(im) == [URL]


def test_qr_e_quadrado_nitido_e_cabe_no_lado():
    # Arrange / Act
    im = gerar_qr(URL, "M", 355)
    # Assert
    assert im.width == im.height <= 355
    assert set(im.tobytes()) == {0, 255}


def test_zona_de_silencio_branca():
    # Arrange
    im = gerar_qr(URL, "M", 600)
    # Act
    borda = [im.getpixel((x, 0)) for x in range(im.width)]
    # Assert
    assert set(borda) == {255}
    assert BORDA_MODULOS == 4


def test_correcao_h_continua_legivel_com_parte_coberta():
    # Arrange: etiqueta riscada/suja no meio (~14% da area util coberta)
    im = gerar_qr(URL, "H", 600)
    lado = im.width
    # Act
    meio = lado // 2
    im.paste(128, (meio - lado // 7, meio - lado // 7, meio + lado // 7, meio + lado // 7))
    # Assert
    assert ler_qr(im) == [URL]


def test_url_longa_ainda_e_legivel():
    # Arrange
    url = "https://fotos.aipcell.test/captures/" + "a" * 470
    # Act
    im = gerar_qr(url, "H", 355)
    # Assert
    assert ler_qr(im) == [url]


def test_recusa_lado_pequeno_demais_e_correcao_invalida():
    # Arrange / Act / Assert
    with pytest.raises(ValueError):
        gerar_qr(URL, "M", 10)
    with pytest.raises(ValueError):
        gerar_qr(URL, "L", 600)
