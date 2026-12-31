"""POST /qr/generate de ponta a ponta: a 1a imagem entra, um PNG com QR legivel sai."""

from io import BytesIO

import httpx
import pytest
from PIL import Image

from app import contrato, main
from app.config import Configuracao
from app.etiqueta import ALTURA, LARGURA
from app.imagem import MAX_IMAGEM_BYTES

from .conftest import ALVO, FOTO_URL, HOSTS, SEGREDO, auth, campos, jpeg, ler_qr, png, token

PROBLEMA = "application/problem+json"


def enviar(cliente, dados=None, *, arquivo=None, tipo="image/jpeg", headers=None, params=None, **alterar):
    arquivos = None if arquivo is None else {"imagem": ("foto.jpg", arquivo, tipo)}
    return cliente.post("/qr/generate", data=dados if dados is not None else campos(**alterar),
                        files=arquivos, headers=auth() if headers is None else headers, params=params)


def erros(resposta) -> list[tuple[str, str]]:
    return [(e["campo"], e["codigo"]) for e in resposta.json()["erros"]]


def test_health(cliente):
    # Arrange / Act
    r = cliente.get("/health")
    # Assert
    assert r.status_code == 200 and r.json() == {"status": "ok"}


def test_etiqueta_a_partir_da_primeira_imagem(cliente):
    # Arrange
    foto = jpeg(1200, 900, cor=(30, 144, 255))
    # Act
    r = enviar(cliente, arquivo=foto)
    # Assert
    assert r.status_code == 200
    assert r.headers["content-type"] == "image/png"
    assert r.headers["cache-control"] == "no-store"
    etiqueta = Image.open(BytesIO(r.content))
    assert etiqueta.format == "PNG" and etiqueta.size == (LARGURA, ALTURA)
    assert ler_qr(r.content) == [ALVO]


def test_etiqueta_de_os_sem_valor_do_servico(cliente):
    # Arrange: na recepcao do aparelho ainda nao ha valor do servico
    dados = campos(categoria="assistencia_tecnica", sku="OS-0042", nome="Troca de tela Galaxy A54", preco_centavos=None)
    # Act
    r = enviar(cliente, dados, arquivo=jpeg())
    # Assert
    assert r.status_code == 200
    assert ler_qr(r.content) == [ALVO]


def test_qr_only_aponta_para_a_url_da_primeira_foto(cliente):
    # Arrange: o QR leva direto para a 1a foto ja enviada ao storage
    dados = campos(target_url=FOTO_URL, mode="qr_only", ecc="H")
    # Act
    r = enviar(cliente, dados, arquivo=jpeg())
    # Assert
    assert r.status_code == 200
    im = Image.open(BytesIO(r.content))
    assert im.width == im.height <= 600
    assert ler_qr(r.content) == [FOTO_URL]


def test_mode_pela_query(cliente):
    # Arrange / Act
    r = enviar(cliente, arquivo=jpeg(), params={"mode": "qr_only"})
    # Assert
    assert r.status_code == 200
    assert Image.open(BytesIO(r.content)).size != (LARGURA, ALTURA)


def test_mode_divergente_entre_query_e_form(cliente):
    # Arrange / Act
    r = enviar(cliente, campos(mode="label"), arquivo=jpeg(), params={"mode": "qr_only"})
    # Assert
    assert r.status_code == 400
    assert erros(r) == [("mode", "nao_permitido")]


def test_locacao_e_nome_reais_sao_aceitos(cliente):
    # Arrange: regra anti-falsa-rejeicao
    dados = campos(locacao="  Prateleira   A2 (Fones) ", nome="Pel\u0131cula 3D iPhone 13 / Tela",
                   sku="CAP-3D/13 (TELA)", categoria="capas_protecao")
    # Act
    r = enviar(cliente, dados, arquivo=jpeg())
    # Assert
    assert r.status_code == 200
    assert ler_qr(r.content) == [ALVO]


@pytest.mark.parametrize(
    ("alterar", "esperado"),
    [
        ({"sku": None}, ("sku", "obrigatorio")),
        ({"sku": "-FON"}, ("sku", "invalido")),
        ({"sku": "S" * 41}, ("sku", "tamanho")),
        ({"nome": "x"}, ("nome", "tamanho")),
        ({"nome": None}, ("nome", "obrigatorio")),
        ({"categoria": "celulares"}, ("categoria", "invalido")),
        ({"categoria": None}, ("categoria", "obrigatorio")),
        ({"locacao": "=HYPERLINK(\"x\")"}, ("locacao", "invalido")),
        ({"locacao": None}, ("locacao", "obrigatorio")),
        ({"locacao": "L" * 61}, ("locacao", "tamanho")),
        ({"preco_centavos": "39,90"}, ("preco_centavos", "tipo")),
        ({"preco_centavos": "-1"}, ("preco_centavos", "tipo")),
        ({"preco_centavos": "10000001"}, ("preco_centavos", "invalido")),
        ({"preco_centavos": None}, ("preco_centavos", "obrigatorio")),
        ({"target_url": "javascript:alert(1)"}, ("target_url", "invalido")),
        ({"target_url": None}, ("target_url", "obrigatorio")),
        ({"mode": "pdf"}, ("mode", "invalido")),
        ({"ecc": "L"}, ("ecc", "invalido")),
        ({"armazenar": "talvez"}, ("armazenar", "invalido")),
        ({"cor": "azul"}, ("cor", "desconhecido")),
    ],
)
def test_campos_invalidos_sao_400_com_o_campo(cliente, alterar, esperado):
    # Arrange
    dados = campos(**alterar)
    # Act
    r = enviar(cliente, dados, arquivo=jpeg())
    # Assert
    assert r.status_code == 400
    assert r.headers["content-type"] == PROBLEMA
    assert r.json()["type"] == "https://aipcell/captura/probs/qr-invalid-request"
    assert erros(r) == [esperado]


def test_campo_repetido(cliente):
    # Arrange
    corpo = [(k, (None, v)) for k, v in campos().items()] + [("sku", (None, "OUTRO")), ("imagem", ("f.jpg", jpeg(), "image/jpeg"))]
    # Act
    r = cliente.post("/qr/generate", files=corpo, headers=auth())
    # Assert
    assert r.status_code == 400
    assert erros(r) == [("sku", "duplicado")]


def test_query_desconhecida_e_repetida(cliente):
    # Arrange / Act
    r = enviar(cliente, arquivo=jpeg(), params=[("x", "1"), ("mode", "label"), ("mode", "label")])
    # Assert
    assert r.status_code == 400
    assert sorted(erros(r)) == [("mode", "duplicado"), ("x", "desconhecido")]


def test_sem_imagem(cliente):
    # Arrange / Act
    r = enviar(cliente)
    # Assert
    assert r.status_code == 400
    assert erros(r) == [("imagem", "obrigatorio")]


def test_imagem_como_texto(cliente):
    # Arrange
    dados = campos(imagem="nao sou arquivo")
    # Act
    r = enviar(cliente, dados)
    # Assert
    assert r.status_code == 400
    assert erros(r) == [("imagem", "tipo")]


def test_texto_enviado_como_arquivo(cliente):
    # Arrange
    arquivos = {"imagem": ("f.jpg", jpeg(), "image/jpeg"), "sku": ("sku.txt", b"FON-1", "text/plain")}
    dados = campos(sku=None)
    # Act
    r = cliente.post("/qr/generate", data=dados, files=arquivos, headers=auth())
    # Assert
    assert r.status_code == 400


def test_imagem_e_url_juntas(cliente):
    # Arrange
    dados = campos(imagem_url=FOTO_URL)
    # Act
    r = enviar(cliente, dados, arquivo=jpeg())
    # Assert
    assert r.status_code == 400
    assert erros(r) == [("imagem_url", "nao_permitido")]


@pytest.mark.parametrize(
    "url",
    [
        "https://evil.test/captures/a.jpg",
        "https://fotos.aipcell.test/outros/a.jpg",
        "https://fotos.aipcell.test/captures/../a.jpg",
        "http://fotos.aipcell.test/captures/a.jpg",
        "https://169.254.169.254/captures/a.jpg",
        "https://fotos.aipcell.test:8080/captures/a.jpg",
    ],
)
def test_url_fora_do_storage_nunca_e_buscada(cliente_com, url):
    # Arrange: SSRF; o transporte falha o teste se for chamado
    def transporte(_: httpx.Request) -> httpx.Response:
        raise AssertionError("nao deveria buscar")

    cliente = cliente_com(transporte=httpx.MockTransport(transporte))
    # Act
    r = enviar(cliente, campos(imagem_url=url))
    # Assert
    assert r.status_code == 400
    assert erros(r) == [("imagem_url", "nao_permitido")]


def _cliente_storage(cliente_com, resposta: httpx.Response | Exception, pedidos: list | None = None):
    def transporte(req: httpx.Request) -> httpx.Response:
        if pedidos is not None:
            pedidos.append(req)
        if isinstance(resposta, Exception):
            raise resposta
        return resposta

    return cliente_com(transporte=httpx.MockTransport(transporte))


def test_busca_a_primeira_foto_no_storage(cliente_com):
    # Arrange
    pedidos: list[httpx.Request] = []
    cliente = _cliente_storage(cliente_com, httpx.Response(200, content=jpeg(), headers={"content-type": "image/jpeg"}), pedidos)
    # Act
    r = enviar(cliente, campos(imagem_url="https://loja1.blob.upstash.io/captures/a/foto.jpg"))
    # Assert
    assert r.status_code == 200
    assert [str(p.url) for p in pedidos] == ["https://loja1.blob.upstash.io/captures/a/foto.jpg"]
    assert "authorization" not in pedidos[0].headers
    assert ler_qr(r.content) == [ALVO]


def test_storage_sem_content_type_de_imagem_usa_os_magic_bytes(cliente_com):
    # Arrange
    cliente = _cliente_storage(cliente_com, httpx.Response(200, content=jpeg(), headers={"content-type": "application/octet-stream"}))
    # Act
    r = enviar(cliente, campos(imagem_url=FOTO_URL))
    # Assert
    assert r.status_code == 200


@pytest.mark.parametrize(
    ("resposta", "status"),
    [
        (httpx.Response(302, headers={"location": "https://169.254.169.254/"}), 502),
        (httpx.Response(404), 502),
        (httpx.ConnectError("recusado"), 502),
        (httpx.ReadTimeout("lento"), 502),
        (httpx.Response(200, content=b"x" * (MAX_IMAGEM_BYTES + 1)), 413),
        (httpx.Response(200, content=b"x", headers={"content-length": str(MAX_IMAGEM_BYTES + 1)}), 413),
        (httpx.Response(200, content=png(Image.new("RGB", (9, 9))), headers={"content-type": "image/jpeg"}), 415),
        (httpx.Response(200, content=b"<html>", headers={"content-type": "text/html"}), 415),
    ],
    ids=["redirect", "404", "conexao", "timeout", "grande", "content-length", "tipo-divergente", "html"],
)
def test_falhas_do_storage(cliente_com, resposta, status):
    # Arrange
    cliente = _cliente_storage(cliente_com, resposta)
    # Act
    r = enviar(cliente, campos(imagem_url=FOTO_URL))
    # Assert
    assert r.status_code == status
    assert r.headers["content-type"] == PROBLEMA


def test_arquivo_maior_que_2_mib(cliente):
    # Arrange
    grande = jpeg() + b"\x00" * (MAX_IMAGEM_BYTES)
    # Act
    r = enviar(cliente, arquivo=grande)
    # Assert
    assert r.status_code == 413


def test_arquivo_um_pouco_acima_de_2_mib_cabe_no_corpo_mas_e_recusado(cliente):
    # Arrange: o corpo inteiro ainda cabe no limite, so a imagem passa de 2 MiB
    grande = jpeg() + b"\x00" * (MAX_IMAGEM_BYTES + 10 - len(jpeg()))
    # Act
    r = enviar(cliente, arquivo=grande)
    # Assert
    assert r.status_code == 413
    assert r.json()["type"].endswith("qr-image-too-large")


def test_content_length_acima_do_limite_nem_e_lido(cliente):
    # Arrange
    cab = {**auth(), "content-type": "multipart/form-data; boundary=x", "content-length": str(10 * 1024 * 1024)}
    # Act
    r = cliente.post("/qr/generate", content=b"", headers=cab)
    # Assert
    assert r.status_code == 413


def test_corpo_em_pedacos_acima_do_limite(cliente):
    # Arrange: sem Content-Length (chunked)
    def pedacos():
        for _ in range(40):
            yield b"x" * (64 * 1024)

    cab = {**auth(), "content-type": "multipart/form-data; boundary=x"}
    # Act
    r = cliente.post("/qr/generate", content=pedacos(), headers=cab)
    # Assert
    assert r.status_code == 413


def test_multipart_quebrado(cliente):
    # Arrange
    cab = {**auth(), "content-type": "multipart/form-data"}
    # Act
    r = cliente.post("/qr/generate", content=b"--x\r\nlixo", headers=cab)
    # Assert
    assert r.status_code == 400
    assert r.headers["content-type"] == PROBLEMA


def test_dois_arquivos_sao_recusados(cliente):
    # Arrange
    corpo = [(k, (None, v)) for k, v in campos().items()] + [
        ("imagem", ("a.jpg", jpeg(), "image/jpeg")), ("extra", ("b.jpg", jpeg(), "image/jpeg"))]
    # Act
    r = cliente.post("/qr/generate", files=corpo, headers=auth())
    # Assert
    assert r.status_code == 400
    assert r.headers["content-type"] == PROBLEMA


def test_json_nao_e_aceito(cliente):
    # Arrange / Act
    r = cliente.post("/qr/generate", json=campos(), headers=auth())
    # Assert
    assert r.status_code == 415


@pytest.mark.parametrize(
    ("arquivo", "tipo", "status"),
    [
        (png(Image.new("RGB", (20, 20))), "image/jpeg", 415),
        (b"GIF89a" + b"\x00" * 40, "image/gif", 415),
        (b"<svg xmlns='http://www.w3.org/2000/svg'/>", "image/png", 415),
        (jpeg()[:200], "image/jpeg", 400),
    ],
    ids=["png-como-jpeg", "gif", "svg", "cortado"],
)
def test_tipo_real_do_arquivo(cliente, arquivo, tipo, status):
    # Arrange / Act
    r = enviar(cliente, arquivo=arquivo, tipo=tipo)
    # Assert
    assert r.status_code == status
    if status == 400:
        assert erros(r) == [("imagem", "invalido")]


def test_png_enviado_como_png(cliente):
    # Arrange / Act
    r = enviar(cliente, arquivo=png(Image.new("RGBA", (300, 300), (0, 200, 0, 128))), tipo="image/png")
    # Assert
    assert r.status_code == 200


def test_armazenar_grava_e_devolve_url_do_storage(cliente_com, tmp_path):
    # Arrange
    cfg = Configuracao(jwt_secret=SEGREDO, hosts_blob=HOSTS, armazenamento_dir=tmp_path,
                       armazenamento_base_url="https://fotos.aipcell.test")
    cliente = cliente_com(cfg)
    # Act
    r = enviar(cliente, campos(armazenar="true", mode="qr_only"), arquivo=jpeg())
    # Assert
    assert r.status_code == 201
    corpo = r.json()
    assert contrato.url_blob_valida(corpo["qr_code_url"], 512, list(HOSTS))
    chave = corpo["qr_code_url"].removeprefix("https://fotos.aipcell.test/")
    gravado = (tmp_path / chave).read_bytes()
    assert ler_qr(gravado) == [ALVO]
    assert corpo["bytes"] == len(gravado) and len(corpo["sha256"]) == 64
    assert list(tmp_path.rglob("*.tmp")) == []


def test_armazenar_sem_storage_configurado(cliente):
    # Arrange / Act
    r = enviar(cliente, campos(armazenar="1"), arquivo=jpeg())
    # Assert
    assert r.status_code == 503
    assert r.json()["type"].endswith("qr-storage-unavailable")


@pytest.mark.parametrize(
    ("headers", "status", "tipo"),
    [
        ({}, 401, "missing-token"),
        ({"Authorization": "Bearer lixo"}, 401, "invalid-token"),
        ({"Authorization": f"Bearer {token('operador_estoque')}"}, 403, "forbidden"),
    ],
)
def test_autenticacao(cliente, headers, status, tipo):
    # Arrange / Act
    r = enviar(cliente, arquivo=jpeg(), headers=headers)
    # Assert
    assert r.status_code == status
    assert r.headers["content-type"] == PROBLEMA
    assert r.json()["type"] == f"https://aipcell/captura/probs/{tipo}"


@pytest.mark.parametrize("papel", ["operador", "tecnico", "admin"])
def test_todos_os_papeis_geram_qr(cliente, papel):
    # Arrange / Act
    r = enviar(cliente, arquivo=jpeg(), headers=auth(papel))
    # Assert
    assert r.status_code == 200


def test_limite_por_usuario(cliente_com):
    # Arrange
    cliente = cliente_com(Configuracao(jwt_secret=SEGREDO, hosts_blob=HOSTS, requisicoes_por_minuto=1))
    # Act
    primeira = enviar(cliente, arquivo=jpeg())
    segunda = enviar(cliente, arquivo=jpeg())
    # Assert
    assert primeira.status_code == 200
    assert segunda.status_code == 429
    assert segunda.headers["retry-after"] == "60"


def test_preflight_cors_do_balcao(cliente):
    # Arrange
    cab = {"Origin": "https://balcao.aipcell.test", "Access-Control-Request-Method": "POST"}
    # Act
    r = cliente.options("/qr/generate", headers=cab)
    # Assert
    assert r.status_code == 204
    assert r.headers["access-control-allow-origin"] == "https://balcao.aipcell.test"


def test_resposta_png_leva_cors(cliente):
    # Arrange
    cab = {**auth(), "Origin": "https://balcao.aipcell.test"}
    # Act
    r = enviar(cliente, arquivo=jpeg(), headers=cab)
    # Assert
    assert r.status_code == 200
    assert r.headers["access-control-allow-origin"] == "https://balcao.aipcell.test"


def test_erro_inesperado_vira_500_sem_detalhes(cliente, monkeypatch):
    # Arrange
    def explodir(*_):
        raise RuntimeError("segredo interno")

    monkeypatch.setattr(main, "gerar_png", explodir)
    # Act
    r = enviar(cliente, arquivo=jpeg())
    # Assert
    assert r.status_code == 500
    assert r.headers["content-type"] == PROBLEMA
    assert "segredo interno" not in r.text


def test_app_do_ambiente(monkeypatch):
    # Arrange
    monkeypatch.setenv("JWT_SECRET", SEGREDO.decode())
    # Act
    app = main.criar_app_do_ambiente()
    # Assert
    assert any(getattr(r, "path", None) == "/qr/generate" for r in app.routes)
