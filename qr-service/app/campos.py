"""Campos do POST /qr/generate, com as mesmas regras de texto do contrato da captura."""

from __future__ import annotations

import re
from collections.abc import Sequence
from dataclasses import dataclass

from starlette.datastructures import FormData, QueryParams, UploadFile

from .contrato import (
    CATEGORIAS,
    LIMITES,
    ErroCampo,
    ErrosValidacao,
    _validar_centavos,
    _validar_nome,
    _validar_rotulo,
    aparar,
    colapsar,
    sku_valido,
    url_blob_valida,
    url_https_valida,
)

CAMPOS_FORM = frozenset({
    "imagem", "imagem_url", "sku", "nome", "categoria", "preco_centavos",
    "locacao", "target_url", "mode", "ecc", "armazenar",
})
CAMPOS_QUERY = frozenset({"mode"})
MODOS = ("label", "qr_only")
CORRECOES = ("M", "H")
_INTEIRO = re.compile(r"[0-9]{1,12}")
_BOOLEANOS = {"true": True, "1": True, "false": False, "0": False}


@dataclass(frozen=True)
class PedidoQR:
    sku: str
    nome: str
    categoria: str
    preco_centavos: int | None  # None so em OS (valor do servico opcional)
    locacao: str
    target_url: str
    mode: str
    ecc: str
    armazenar: bool
    imagem: UploadFile | None
    imagem_url: str | None


def ler_pedido(form: FormData, query: QueryParams, hosts_blob: Sequence[str]) -> PedidoQR:
    erros: list[ErroCampo] = []

    def erro(campo: str, codigo: str) -> None:
        erros.append(ErroCampo(campo, codigo))

    valores: dict[str, str | UploadFile] = {}
    for chave, valor in form.multi_items():
        if chave not in CAMPOS_FORM:
            erro(chave, "desconhecido")
        elif chave in valores:
            erro(chave, "duplicado")
        else:
            valores[chave] = valor
    for chave in query.keys():
        if chave not in CAMPOS_QUERY:
            erro(chave, "desconhecido")
        elif len(query.getlist(chave)) > 1:
            erro(chave, "duplicado")

    def texto(campo: str) -> str:
        v = valores.get(campo)
        if v is None:
            return ""
        if not isinstance(v, str):
            erro(campo, "tipo")
            return ""
        return v

    sku = colapsar(texto("sku"))
    if not sku:
        erro("sku", "obrigatorio")
    elif len(sku) > LIMITES["sku_max"]:
        erro("sku", "tamanho")
    elif not sku_valido(sku):
        erro("sku", "invalido")

    nome = colapsar(texto("nome"))
    _validar_nome(erro, "nome", nome)

    categoria = texto("categoria").strip()
    if categoria not in CATEGORIAS:
        erro("categoria", "invalido" if categoria else "obrigatorio")

    locacao = colapsar(texto("locacao"))
    if not locacao:
        erro("locacao", "obrigatorio")
    else:
        _validar_rotulo(erro, "locacao", locacao, LIMITES["locacao_max"])

    preco_bruto = aparar(texto("preco_centavos"))
    preco: int | None = None
    if preco_bruto and not _INTEIRO.fullmatch(preco_bruto):
        erro("preco_centavos", "tipo")
    elif preco_bruto:
        preco = int(preco_bruto)
    eh_os = categoria in CATEGORIAS and CATEGORIAS[categoria]["tipo"] == "OS"
    _validar_centavos(erro, "preco_centavos", preco,
                      obrigatorio=not eh_os and "preco_centavos" not in {e.campo for e in erros})

    alvo = aparar(texto("target_url"))
    if not alvo:
        erro("target_url", "obrigatorio")
    elif not url_https_valida(alvo, LIMITES["url_max"], None):
        erro("target_url", "invalido")

    modo_form, modo_query = texto("mode").strip(), query.get("mode", "").strip()
    if modo_form and modo_query and modo_form != modo_query:
        erro("mode", "nao_permitido")
    modo = modo_form or modo_query or "label"
    if modo not in MODOS:
        erro("mode", "invalido")

    ecc = texto("ecc").strip() or "M"
    if ecc not in CORRECOES:
        erro("ecc", "invalido")

    armazenar_bruto = texto("armazenar").strip().lower() or "false"
    if armazenar_bruto not in _BOOLEANOS:
        erro("armazenar", "invalido")

    imagem = valores.get("imagem")
    if imagem is not None and not isinstance(imagem, UploadFile):
        erro("imagem", "tipo")
        imagem = None
    imagem_url = aparar(texto("imagem_url")) or None
    if imagem is None and imagem_url is None and "imagem" not in {e.campo for e in erros}:
        erro("imagem", "obrigatorio")
    elif imagem is not None and imagem_url is not None:
        erro("imagem_url", "nao_permitido")
    elif imagem_url is not None and not url_blob_valida(imagem_url, LIMITES["url_max"], list(hosts_blob)):
        erro("imagem_url", "nao_permitido")

    if erros:
        raise ErrosValidacao(erros)
    return PedidoQR(
        sku=sku, nome=nome, categoria=categoria, preco_centavos=preco, locacao=locacao,
        target_url=alvo, mode=modo, ecc=ecc, armazenar=_BOOLEANOS[armazenar_bruto],
        imagem=imagem, imagem_url=imagem_url,
    )
