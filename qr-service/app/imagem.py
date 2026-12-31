"""Leitura segura da 1a imagem: magic bytes, limite de pixels, EXIF e RGB."""

from __future__ import annotations

import warnings
from io import BytesIO

from PIL import Image, ImageOps, UnidentifiedImageError

MAGIC_JPEG = b"\xff\xd8\xff"
MAGIC_PNG = b"\x89PNG\r\n\x1a\n"
FORMATO_POR_MIME = {"image/jpeg": "JPEG", "image/png": "PNG"}
MAX_IMAGEM_BYTES = 2 * 1024 * 1024
MAX_PIXELS = 50_000_000
LADO_NORMALIZADA = 1024


class ImagemInvalida(ValueError):
    """codigo: tipo (nao e JPEG/PNG ou diverge do declarado), grande_demais, corrompida."""

    def __init__(self, codigo: str, detalhe: str):
        super().__init__(detalhe)
        self.codigo = codigo
        self.detalhe = detalhe


def detectar_mime(dados: bytes) -> str | None:
    if dados.startswith(MAGIC_JPEG):
        return "image/jpeg"
    if dados.startswith(MAGIC_PNG):
        return "image/png"
    return None


def _para_rgb(im: Image.Image) -> Image.Image:
    if im.mode.startswith("I"):
        im = im.convert("I").point(lambda v: v * (1 / 256)).convert("L")
    if im.mode == "P":
        im = im.convert("RGBA")
    if im.mode in ("RGBA", "LA", "PA") or "transparency" in im.info:
        im = im.convert("RGBA")
        fundo = Image.new("RGB", im.size, (255, 255, 255))
        fundo.paste(im, mask=im.getchannel("A"))
        return fundo
    return im.convert("RGB")


def carregar_imagem(dados: bytes, declarado: str | None = None, lado: int = LADO_NORMALIZADA) -> Image.Image:
    """Valida e normaliza: orientacao do EXIF aplicada, RGB sobre branco e no maximo `lado` px."""
    mime = detectar_mime(dados)
    if mime is None:
        raise ImagemInvalida("tipo", "a imagem precisa ser JPEG ou PNG")
    if declarado is not None and declarado.split(";")[0].strip().lower() != mime:
        raise ImagemInvalida("tipo", f"o tipo declarado ({declarado}) nao bate com o arquivo ({mime})")
    try:
        with warnings.catch_warnings():
            warnings.simplefilter("error", Image.DecompressionBombWarning)
            with Image.open(BytesIO(dados), formats=[FORMATO_POR_MIME[mime]]) as aberta:
                largura, altura = aberta.size
                if largura * altura > MAX_PIXELS:
                    raise ImagemInvalida("grande_demais", f"imagem com {largura}x{altura} px passa do limite")
                if aberta.format == "JPEG":
                    aberta.draft("RGB", (lado * 2, lado * 2))
                im = ImageOps.exif_transpose(aberta)
                im.load()
        im = _para_rgb(im)
        im.thumbnail((lado, lado), Image.Resampling.LANCZOS)
        return im
    except ImagemInvalida:
        raise
    except (UnidentifiedImageError, Image.DecompressionBombError, Image.DecompressionBombWarning,
            OSError, ValueError, SyntaxError, EOFError) as exc:
        raise ImagemInvalida("corrompida", "a imagem esta corrompida ou incompleta") from exc


def png_bytes(im: Image.Image) -> bytes:
    buf = BytesIO()
    im.save(buf, "PNG", optimize=True)
    return buf.getvalue()
