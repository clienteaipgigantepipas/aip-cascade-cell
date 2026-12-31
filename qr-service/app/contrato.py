"""Contrato da captura em Pydantic.

Le o mesmo contracts/categorias.json do Go e do TypeScript, e e testado
contra os mesmos fixtures (contracts/fixtures). A ordem e a mesma do Go:
1) tipos e chaves (Pydantic strict, extra=forbid), 2) normalizacao e regras.
"""

from __future__ import annotations

import json
import os
import re
import unicodedata
from dataclasses import dataclass, field
from datetime import date
from pathlib import Path
from typing import Any
from urllib.parse import urlsplit

from pydantic import BaseModel, ConfigDict, ValidationError


def _dir_contratos() -> Path:
    env = os.environ.get("CONTRATOS_DIR")
    return Path(env) if env else Path(__file__).resolve().parents[2] / "contracts"


CATALOGO: dict[str, Any] = json.loads((_dir_contratos() / "categorias.json").read_text(encoding="utf-8"))
CATEGORIAS: dict[str, dict[str, Any]] = {c["slug"]: c for c in sorted(CATALOGO["categorias"], key=lambda c: c["ordem"])}
SERVICOS_OS = frozenset(s["codigo"] for s in CATALOGO["servicos_os"])
ESTADOS_PRODUTO = frozenset(CATALOGO["estados_produto"])
LIMITES: dict[str, int] = CATALOGO["limites"]
PREFIXO_BLOB: str = CATALOGO["prefixo_blob"]


class DadosOS(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)

    servico: str | None = None
    defeito: str | None = None
    aparelho_modelo: str | None = None
    cliente_nome: str | None = None
    cliente_telefone: str | None = None
    orcamento_centavos: int | None = None
    prazo: str | None = None


class Captura(BaseModel):
    """Produto de balcao ou ordem de servico (OS). Opcionais ausentes = None."""

    model_config = ConfigDict(extra="forbid", strict=True)

    request_id: str | None = None
    categoria: str | None = None
    tipo: str | None = None
    subcategoria: str | None = None
    sku: str | None = None
    nome: str | None = None
    modelo: str | None = None
    locacao: str | None = None
    preco_centavos: int | None = None
    quantidade: int | None = None
    estado: str | None = None
    fotos: list[str] | None = None
    qr_code_url: str | None = None
    target_url: str | None = None
    os: DadosOS | None = None

    @property
    def foto_principal(self) -> str | None:
        return self.fotos[0] if self.fotos else None

    @property
    def aba(self) -> str | None:
        cat = CATEGORIAS.get(self.categoria or "")
        return cat["aba"] if cat else None


@dataclass(frozen=True)
class ErroCampo:
    campo: str
    codigo: str


class ErrosValidacao(Exception):
    """Captura recusada (HTTP 400, nunca reenviada)."""

    def __init__(self, erros: list[ErroCampo]):
        self.erros = erros
        super().__init__("captura invalida: " + "; ".join(f"{e.campo}: {e.codigo}" for e in erros))

    @property
    def campos(self) -> list[str]:
        return [e.campo for e in self.erros]


@dataclass
class Regras:
    """ALLOWED_BLOB_HOSTS: fotos e QR so podem estar nesses hosts."""

    hosts_blob_permitidos: list[str] = field(default_factory=list)


# --- regras de texto (iguais as do Go em internal/domain/texto.go) ---

_ESPACOS = frozenset(" \t\n\r\f\v\u00a0\u1680\u202f\u205f\u3000") | {chr(c) for c in range(0x2000, 0x200B)}
# – — ‘ ’ “ ” º ª: teclados de celular trocam - e aspas por essas formas sozinhos (anti-falsa-rejeicao)
_PONTUACAO_ROTULO = " ()[]./:_#+,&'\"-°\u2013\u2014\u2018\u2019\u201c\u201d\u00ba\u00aa"
_PONTUACAO_SKU = " ()./:_#+-"
_UUID = re.compile(r"[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")
_DATA = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}")
_ESCAPE_RUIM = re.compile(r"%([^0-9A-Fa-f]|[0-9A-Fa-f][^0-9A-Fa-f]|[0-9A-Fa-f]?$)")
_HOST = re.compile(r"[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*")


def _aparar_espacos(s: str) -> str:
    inicio, fim = 0, len(s)
    while inicio < fim and s[inicio] in _ESPACOS:
        inicio += 1
    while fim > inicio and s[fim - 1] in _ESPACOS:
        fim -= 1
    return s[inicio:fim]


def colapsar(s: str) -> str:
    """NFC, cada sequencia de espacos vira um espaco, e apara as pontas."""
    partes, atual = [], []
    for ch in unicodedata.normalize("NFC", s):
        if ch in _ESPACOS:
            if atual:
                partes.append("".join(atual))
                atual = []
        else:
            atual.append(ch)
    if atual:
        partes.append("".join(atual))
    return " ".join(partes)


def aparar(s: str) -> str:
    """NFC e apara as pontas, mantendo quebras de linha internas."""
    return _aparar_espacos(unicodedata.normalize("NFC", s).replace("\r\n", "\n"))


def _cat(ch: str) -> str:
    return unicodedata.category(ch)


def _letra_ou_numero(ch: str) -> bool:
    return _cat(ch)[0] in "LN"


def rotulo_valido(s: str) -> bool:
    if not s or not _letra_ou_numero(s[0]):
        return False
    return all(_letra_ou_numero(ch) or _cat(ch)[0] == "M" or ch in _PONTUACAO_ROTULO for ch in s[1:])


def sku_valido(s: str) -> bool:
    if not s or not _letra_ou_numero(s[0]):
        return False
    return all(_letra_ou_numero(ch) or ch in _PONTUACAO_SKU for ch in s[1:])


def sem_controle(s: str, permitidos: str = "") -> bool:
    return all(_cat(ch) != "Cc" or ch in permitidos for ch in s)


def data_valida(s: str) -> bool:
    if not _DATA.fullmatch(s) or s.startswith("0000"):
        return False
    try:
        date.fromisoformat(s)
    except ValueError:
        return False
    return True


def normalizar_telefone(s: str) -> str | None:
    digitos = []
    for ch in _aparar_espacos(s):
        if "0" <= ch <= "9":
            digitos.append(ch)
        elif ch not in " ()+-":
            return None
    d = "".join(digitos)
    if len(d) in (12, 13) and d.startswith("55"):
        d = d[2:]
    if len(d) not in (10, 11) or d[0] == "0":
        return None
    return d


def host_permitido(host: str, hosts: list[str]) -> bool:
    host = host.lower()
    for h in hosts:
        h = h.strip().lower()
        if h.startswith("*."):
            if host.endswith("." + h[2:]):
                return True
        elif h and host == h:
            return True
    return False


def url_https_valida(raw: str, maximo: int, hosts: list[str] | None) -> bool:
    """https sem userinfo, porta, espacos ou barra invertida. hosts None = qualquer host."""
    if len(raw) > maximo or not raw.lower().startswith("https://"):
        return False
    if any(ch in _ESPACOS or ch.isspace() or _cat(ch) == "Cc" or ch == "\\" for ch in raw):
        return False
    if _ESCAPE_RUIM.search(raw):
        return False
    try:
        partes = urlsplit(raw)
        porta = partes.port
    except ValueError:
        return False
    # Qualquer ":" na autoridade (porta, mesmo vazia) e recusado, como no Go e no TS.
    if partes.scheme != "https" or "@" in partes.netloc or porta is not None or ":" in partes.netloc:
        return False
    host = (partes.hostname or "").lower()
    if not _HOST.fullmatch(host):
        return False
    return True if hosts is None else host_permitido(host, hosts)


def url_blob_valida(raw: str, maximo: int, hosts: list[str] | None, prefixo: str = PREFIXO_BLOB) -> bool:
    """URL de arquivo no storage: host na allowlist, sem query/fragmento e caminho
    prefixo + segmentos nao vazios, nenhum "." ou ".." (nem como %2e)."""
    if hosts is None or not url_https_valida(raw, maximo, hosts) or "?" in raw or "#" in raw:
        return False
    resto = raw[len("https://"):]
    inicio = resto.find("/")
    if inicio < 0 or not resto[inicio:].startswith(prefixo):
        return False
    caminho = resto[inicio + len(prefixo):]
    if not caminho:
        return False
    for seg in caminho.split("/"):
        s = seg.lower().replace("%2e", ".")
        if s in ("", ".", ".."):
            return False
    return True


# --- processamento ---


def _campo(loc: tuple[Any, ...]) -> str:
    return ".".join(str(p) for p in loc)


def decodificar_captura(data: bytes | str) -> Captura:
    """Tipos e chaves exatas. Levanta ErrosValidacao com o caminho de cada erro."""
    try:
        return Captura.model_validate_json(data)
    except ValidationError as exc:
        erros = []
        for e in exc.errors():
            if e["type"] == "json_invalid" or not e["loc"]:
                erros.append(ErroCampo("", "json_invalido"))
            elif e["type"] == "extra_forbidden":
                erros.append(ErroCampo(_campo(e["loc"]), "desconhecido"))
            else:
                erros.append(ErroCampo(_campo(e["loc"]), "tipo"))
        raise ErrosValidacao(erros) from None


def processar_captura(data: bytes | str, regras: Regras) -> Captura:
    return normalizar_e_validar(decodificar_captura(data), regras)


def _vazio_para_none(s: str | None, fn=lambda x: _aparar_espacos(x)) -> str | None:
    if s is None:
        return None
    s = fn(s)
    return s or None


def normalizar_e_validar(c: Captura, regras: Regras) -> Captura:
    """Normaliza (NFC, espacos, request_id minusculo, telefone so digitos) e aplica as regras."""
    lim = LIMITES
    erros: list[ErroCampo] = []

    def erro(campo: str, codigo: str) -> None:
        erros.append(ErroCampo(campo, codigo))

    hosts = list(regras.hosts_blob_permitidos or [])
    d = c.model_dump()

    rid = d["request_id"] or ""
    if not _UUID.fullmatch(rid):
        erro("request_id", "invalido" if rid else "obrigatorio")
    d["request_id"] = rid.lower() or None

    cat = CATEGORIAS.get(d["categoria"] or "")
    if cat is None:
        erro("categoria", "invalido" if d["categoria"] else "obrigatorio")
    if d["tipo"] not in ("PRODUTO", "OS"):
        erro("tipo", "invalido" if d["tipo"] else "obrigatorio")
    elif cat is not None and d["tipo"] != cat["tipo"]:
        erro("tipo", "invalido")

    d["sku"] = colapsar(d["sku"] or "")
    if not d["sku"]:
        erro("sku", "obrigatorio")
    elif len(d["sku"]) > lim["sku_max"]:
        erro("sku", "tamanho")
    elif not sku_valido(d["sku"]):
        erro("sku", "invalido")

    d["nome"] = colapsar(d["nome"] or "")
    _validar_nome(erro, "nome", d["nome"])

    d["modelo"] = colapsar(d["modelo"] or "") or None
    if d["modelo"]:
        _validar_rotulo(erro, "modelo", d["modelo"], lim["modelo_max"])

    d["locacao"] = colapsar(d["locacao"] or "")
    if not d["locacao"]:
        erro("locacao", "obrigatorio")
    else:
        _validar_rotulo(erro, "locacao", d["locacao"], lim["locacao_max"])

    # OS: o valor do servico costuma nao existir na recepcao (so o orcamento), entao e opcional
    eh_os = cat is not None and cat["tipo"] == "OS"
    _validar_centavos(erro, "preco_centavos", d["preco_centavos"], obrigatorio=not eh_os)

    fotos = d["fotos"] or []
    if len(fotos) < lim["fotos_min"]:
        erro("fotos", "obrigatorio")
    elif len(fotos) > lim["fotos_max"]:
        erro("fotos", "tamanho")
    else:
        vistas: set[str] = set()
        for i, f in enumerate(fotos):
            if not url_blob_valida(f, lim["url_max"], hosts):
                erro(f"fotos.{i}", "nao_permitido")
            elif f in vistas:
                erro(f"fotos.{i}", "duplicado")
            vistas.add(f)

    d["qr_code_url"] = _vazio_para_none(d["qr_code_url"])
    if d["qr_code_url"] and not url_blob_valida(d["qr_code_url"], lim["url_max"], hosts):
        erro("qr_code_url", "nao_permitido")
    d["target_url"] = _vazio_para_none(d["target_url"])
    if d["target_url"] and not url_https_valida(d["target_url"], lim["url_max"], None):
        erro("target_url", "invalido")

    d["subcategoria"] = colapsar(d["subcategoria"] or "") or None
    d["estado"] = _vazio_para_none(d["estado"])

    if cat is not None:
        if cat["tipo"] == "OS":
            _validar_os(erro, d)
        else:
            _validar_produto(erro, d, cat)

    if erros:
        raise ErrosValidacao(erros)
    return Captura.model_validate(d)


def _validar_nome(erro, campo: str, valor: str) -> None:
    if not valor:
        erro(campo, "obrigatorio")
    elif not LIMITES["nome_min"] <= len(valor) <= LIMITES["nome_max"]:
        erro(campo, "tamanho")
    elif not sem_controle(valor):
        erro(campo, "invalido")


def _validar_rotulo(erro, campo: str, valor: str, maximo: int) -> None:
    if len(valor) > maximo:
        erro(campo, "tamanho")
    elif not rotulo_valido(valor):
        erro(campo, "invalido")


def _validar_centavos(erro, campo: str, valor: int | None, obrigatorio: bool) -> None:
    if valor is None:
        if obrigatorio:
            erro(campo, "obrigatorio")
        return
    if not 0 <= valor <= LIMITES["centavos_max"]:
        erro(campo, "invalido")


def _validar_produto(erro, d: dict[str, Any], cat: dict[str, Any]) -> None:
    if d["subcategoria"] and d["subcategoria"] not in cat["subcategorias"]:
        erro("subcategoria", "invalido")
    q = d["quantidade"]
    if q is None:
        erro("quantidade", "obrigatorio")
    elif not LIMITES["quantidade_min"] <= q <= LIMITES["quantidade_max"]:
        erro("quantidade", "invalido")
    if not d["estado"]:
        erro("estado", "obrigatorio")
    elif d["estado"] not in ESTADOS_PRODUTO:
        erro("estado", "invalido")
    if d["os"] is not None:
        erro("os", "nao_permitido")


def _validar_os(erro, d: dict[str, Any]) -> None:
    if d["subcategoria"]:
        erro("subcategoria", "nao_permitido")
    if d["quantidade"] is not None:
        erro("quantidade", "nao_permitido")
    if d["estado"]:
        erro("estado", "nao_permitido")
    o = d["os"]
    if o is None:
        erro("os", "obrigatorio")
        return

    if not o["servico"]:
        erro("os.servico", "obrigatorio")
    elif o["servico"] not in SERVICOS_OS:
        erro("os.servico", "invalido")

    o["defeito"] = aparar(o["defeito"] or "")
    if not o["defeito"]:
        erro("os.defeito", "obrigatorio")
    elif not LIMITES["defeito_min"] <= len(o["defeito"]) <= LIMITES["defeito_max"]:
        erro("os.defeito", "tamanho")
    elif not sem_controle(o["defeito"], "\n\t"):
        erro("os.defeito", "invalido")

    o["aparelho_modelo"] = colapsar(o["aparelho_modelo"] or "")
    if not o["aparelho_modelo"]:
        erro("os.aparelho_modelo", "obrigatorio")
    else:
        _validar_rotulo(erro, "os.aparelho_modelo", o["aparelho_modelo"], LIMITES["modelo_max"])

    o["cliente_nome"] = colapsar(o["cliente_nome"] or "")
    _validar_nome(erro, "os.cliente_nome", o["cliente_nome"])

    tel = o["cliente_telefone"] or ""
    if not _aparar_espacos(tel):
        erro("os.cliente_telefone", "obrigatorio")
    elif (normalizado := normalizar_telefone(tel)) is not None:
        o["cliente_telefone"] = normalizado
    else:
        erro("os.cliente_telefone", "invalido")

    _validar_centavos(erro, "os.orcamento_centavos", o["orcamento_centavos"], obrigatorio=False)

    o["prazo"] = _vazio_para_none(o["prazo"])
    if o["prazo"] and not data_valida(o["prazo"]):
        erro("os.prazo", "invalido")
