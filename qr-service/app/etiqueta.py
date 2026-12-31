"""Etiqueta de balcao 800x600: miniatura da 1a foto + QR + nome, SKU, preco e locacao."""

from __future__ import annotations

from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

DIR_FONTES = Path(__file__).resolve().parent / "fontes"
LARGURA, ALTURA = 800, 600
MARGEM = 30
LADO = 355
LARGURA_TEXTO = LARGURA - 2 * MARGEM
RETICENCIAS = "\u2026"

COR_TEXTO = (17, 24, 39)
COR_SECUNDARIA = (75, 85, 99)
COR_FUNDO_FOTO = (243, 244, 246)
COR_BORDA = (209, 213, 219)


@dataclass(frozen=True)
class DadosEtiqueta:
    sku: str
    nome: str
    categoria: str
    preco_centavos: int | None  # None: OS sem valor do servico; a etiqueta mostra so a locacao
    locacao: str


@lru_cache(maxsize=16)
def fonte(negrito: bool, tamanho: int) -> ImageFont.FreeTypeFont:
    arquivo = "Geist-Bold.ttf" if negrito else "Geist-Regular.ttf"
    return ImageFont.truetype(str(DIR_FONTES / arquivo), tamanho)


def formatar_preco(centavos: int) -> str:
    if centavos < 0:
        raise ValueError("preco negativo")
    reais, resto = divmod(centavos, 100)
    return f"R$ {reais:,}".replace(",", ".") + f",{resto:02d}"


def ajustar(texto: str, f: ImageFont.FreeTypeFont, largura: int) -> str:
    """Corta com reticencias ate caber em `largura` px."""
    if f.getlength(texto) <= largura:
        return texto
    while texto and f.getlength(texto + RETICENCIAS) > largura:
        texto = texto[:-1]
    return texto.rstrip() + RETICENCIAS


def quebrar(texto: str, f: ImageFont.FreeTypeFont, largura: int, max_linhas: int) -> list[str]:
    """Quebra por palavra (palavra longa quebra por letra); o excesso vira reticencias na ultima linha."""
    linhas: list[str] = []
    atual = ""
    for palavra in texto.split(" "):
        tentativa = f"{atual} {palavra}" if atual else palavra
        if f.getlength(tentativa) <= largura:
            atual = tentativa
            continue
        if atual:
            linhas.append(atual)
        atual = ""
        for letra in palavra:
            if f.getlength(atual + letra) > largura and atual:
                linhas.append(atual)
                atual = ""
            atual += letra
    if atual:
        linhas.append(atual)
    if len(linhas) > max_linhas:
        linhas = linhas[: max_linhas - 1] + [ajustar(" ".join(linhas[max_linhas - 1:]) + RETICENCIAS, f, largura)]
    return linhas


def _colar_centralizado(fundo: Image.Image, im: Image.Image, x: int, y: int, lado: int) -> None:
    fundo.paste(im, (x + (lado - im.width) // 2, y + (lado - im.height) // 2))


def desenhar_etiqueta(foto: Image.Image, qr: Image.Image, d: DadosEtiqueta) -> Image.Image:
    etiqueta = Image.new("RGB", (LARGURA, ALTURA), (255, 255, 255))
    desenho = ImageDraw.Draw(etiqueta)

    x_foto, x_qr, y = MARGEM, LARGURA - MARGEM - LADO, MARGEM
    desenho.rectangle((x_foto, y, x_foto + LADO - 1, y + LADO - 1), fill=COR_FUNDO_FOTO, outline=COR_BORDA, width=2)
    miniatura = foto.copy()
    miniatura.thumbnail((LADO - 12, LADO - 12), Image.Resampling.LANCZOS)
    _colar_centralizado(etiqueta, miniatura.convert("RGB"), x_foto, y, LADO)
    if qr.width > LADO or qr.height > LADO:
        raise ValueError("QR maior que o espaco da etiqueta")
    _colar_centralizado(etiqueta, qr.convert("RGB"), x_qr, y, LADO)

    y = MARGEM + LADO + 16
    f_nome = fonte(True, 34)
    for linha in quebrar(d.nome, f_nome, LARGURA_TEXTO, 2):
        desenho.text((MARGEM, y), linha, font=f_nome, fill=COR_TEXTO)
        y += 40
    y = MARGEM + LADO + 16 + 80 + 4
    f_meta = fonte(False, 22)
    desenho.text((MARGEM, y), ajustar(f"SKU {d.sku}  \u00b7  {d.categoria}", f_meta, LARGURA_TEXTO),
                 font=f_meta, fill=COR_SECUNDARIA)

    y += 36
    desenho.line((MARGEM, y, LARGURA - MARGEM, y), fill=COR_BORDA, width=2)
    y += 12
    f_preco = fonte(True, 40)
    preco = formatar_preco(d.preco_centavos) if d.preco_centavos is not None else ""
    if preco:
        desenho.text((MARGEM, y), preco, font=f_preco, fill=COR_TEXTO)
    f_local = fonte(False, 24)
    livre = LARGURA_TEXTO - (int(f_preco.getlength(preco)) + 30 if preco else 0)
    local = ajustar(d.locacao, f_local, max(livre, 0))
    desenho.text((LARGURA - MARGEM, y + 10), local, font=f_local, fill=COR_SECUNDARIA, anchor="ra")
    return etiqueta
