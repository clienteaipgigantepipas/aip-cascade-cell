"""QR Code nitido (sem reamostragem): cada modulo vira um quadrado inteiro de pixels."""

from __future__ import annotations

import qrcode
from PIL import Image
from qrcode.constants import ERROR_CORRECT_H, ERROR_CORRECT_M

CORRECOES = {"M": ERROR_CORRECT_M, "H": ERROR_CORRECT_H}
BORDA_MODULOS = 4


def gerar_qr(conteudo: str, correcao: str = "M", lado_max: int = 600) -> Image.Image:
    """Imagem "L" quadrada de no maximo `lado_max` px, com zona de silencio de 4 modulos."""
    if correcao not in CORRECOES:
        raise ValueError(f"correcao invalida: {correcao}")
    codigo = qrcode.QRCode(error_correction=CORRECOES[correcao], border=BORDA_MODULOS, box_size=1)
    codigo.add_data(conteudo)
    codigo.make(fit=True)
    matriz = codigo.get_matrix()
    n = len(matriz)
    caixa = lado_max // n
    if caixa < 1:
        raise ValueError(f"{lado_max} px nao comporta um QR de {n} modulos")
    base = Image.frombytes("L", (n, n), bytes(0 if cel else 255 for linha in matriz for cel in linha))
    return base.resize((n * caixa, n * caixa), Image.Resampling.NEAREST)
