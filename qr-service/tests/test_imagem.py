from io import BytesIO

import pytest
from PIL import Image

from app import imagem
from app.imagem import ImagemInvalida, carregar_imagem, detectar_mime

from .conftest import jpeg, png


@pytest.mark.parametrize(
    ("dados", "esperado"),
    [
        (b"\xff\xd8\xff\xe0resto", "image/jpeg"),
        (b"\x89PNG\r\n\x1a\nresto", "image/png"),
        (b"GIF89a", None),
        (b"<svg xmlns=", None),
        (b"", None),
    ],
)
def test_detectar_mime_pelos_magic_bytes(dados, esperado):
    # Arrange / Act
    mime = detectar_mime(dados)
    # Assert
    assert mime == esperado


def test_aplica_orientacao_do_exif():
    # Arrange: foto deitada (640x480) marcada como girada 90 graus
    dados = jpeg(640, 480, orientacao=6)
    # Act
    im = carregar_imagem(dados, "image/jpeg")
    # Assert
    assert im.size == (480, 640)
    assert im.mode == "RGB"


def test_miniatura_proporcional_sem_distorcer():
    # Arrange
    dados = jpeg(3000, 1500)
    # Act
    im = carregar_imagem(dados, "image/jpeg")
    # Assert
    assert im.size == (1024, 512)


def test_imagem_pequena_nao_e_ampliada():
    # Arrange
    dados = jpeg(300, 200)
    # Act
    im = carregar_imagem(dados)
    # Assert
    assert im.size == (300, 200)


def test_png_transparente_vira_rgb_sobre_branco():
    # Arrange
    rgba = Image.new("RGBA", (50, 50), (255, 0, 0, 0))
    # Act
    im = carregar_imagem(png(rgba), "image/png")
    # Assert
    assert im.mode == "RGB"
    assert im.getpixel((10, 10)) == (255, 255, 255)


@pytest.mark.parametrize("modo", ["L", "LA", "P", "I;16", "CMYK"])
def test_modos_de_cor_viram_rgb(modo):
    # Arrange
    base = Image.new("RGB", (40, 30), (10, 120, 200))
    origem = base.convert(modo) if modo not in ("I;16",) else Image.new("I;16", (40, 30), 30000)
    formato = "JPEG" if modo == "CMYK" else "PNG"
    buf = BytesIO()
    origem.save(buf, formato)
    # Act
    im = carregar_imagem(buf.getvalue())
    # Assert
    assert im.mode == "RGB"
    assert im.size == (40, 30)


def test_paleta_com_transparencia():
    # Arrange
    p = Image.new("P", (20, 20), 0)
    p.putpalette([0, 0, 0, 255, 0, 0] + [0] * 762)
    p.info["transparency"] = 0
    # Act
    im = carregar_imagem(png(p))
    # Assert
    assert im.getpixel((5, 5)) == (255, 255, 255)


def test_recusa_tipo_declarado_diferente_do_arquivo():
    # Arrange: PNG enviado dizendo que e JPEG
    dados = png(Image.new("RGB", (10, 10)))
    # Act
    with pytest.raises(ImagemInvalida) as erro:
        carregar_imagem(dados, "image/jpeg")
    # Assert
    assert erro.value.codigo == "tipo"


def test_aceita_parametros_no_tipo_declarado():
    # Arrange
    dados = jpeg(20, 20)
    # Act
    im = carregar_imagem(dados, "image/jpeg; charset=binary")
    # Assert
    assert im.size == (20, 20)


@pytest.mark.parametrize("dados", [b"GIF89a" + b"\x00" * 100, b"<svg></svg>", b"%PDF-1.7"])
def test_recusa_o_que_nao_e_jpeg_nem_png(dados):
    # Arrange / Act
    with pytest.raises(ImagemInvalida) as erro:
        carregar_imagem(dados, None)
    # Assert
    assert erro.value.codigo == "tipo"


@pytest.mark.parametrize("dados", [jpeg(200, 200)[:300], b"\xff\xd8\xff" + b"\x00" * 50, png(Image.new("RGB", (64, 64)))[:60]])
def test_recusa_arquivo_corrompido_ou_cortado(dados):
    # Arrange / Act
    with pytest.raises(ImagemInvalida) as erro:
        carregar_imagem(dados)
    # Assert
    assert erro.value.codigo == "corrompida"


def test_recusa_imagem_com_pixels_demais(monkeypatch):
    # Arrange
    monkeypatch.setattr(imagem, "MAX_PIXELS", 100 * 100)
    dados = png(Image.new("1", (101, 100)))
    # Act
    with pytest.raises(ImagemInvalida) as erro:
        carregar_imagem(dados)
    # Assert
    assert erro.value.codigo == "grande_demais"


def test_recusa_bomba_de_descompressao(monkeypatch):
    # Arrange: o Pillow avisa antes do nosso limite; o aviso vira erro
    monkeypatch.setattr(Image, "MAX_IMAGE_PIXELS", 1000)
    dados = png(Image.new("1", (100, 100)))
    # Act
    with pytest.raises(ImagemInvalida) as erro:
        carregar_imagem(dados)
    # Assert
    assert erro.value.codigo == "corrompida"
