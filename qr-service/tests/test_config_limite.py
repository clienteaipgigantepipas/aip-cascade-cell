from pathlib import Path

import pytest

from app.config import Configuracao, ConfiguracaoInvalida, parse_hosts
from app.limite_taxa import LimitadorTaxa

from .conftest import SEGREDO


def test_do_ambiente_le_tudo(tmp_path):
    # Arrange
    env = {
        "JWT_SECRET": SEGREDO.decode(),
        "CORS_ALLOWED_ORIGINS": "https://balcao.aipcell.test, http://localhost:3000",
        "ALLOWED_BLOB_HOSTS": "Fotos.AIPCell.test, *.blob.upstash.io",
        "QR_STORAGE_DIR": str(tmp_path),
        "QR_PUBLIC_BASE_URL": "https://fotos.aipcell.test/",
        "QR_RATE_LIMIT_PER_MINUTE": "30",
        "QR_DOWNLOAD_TIMEOUT_SECONDS": "2.5",
    }
    # Act
    cfg = Configuracao.do_ambiente(env)
    # Assert
    assert cfg.cors_origens == ("https://balcao.aipcell.test", "http://localhost:3000")
    assert cfg.hosts_blob == ("fotos.aipcell.test", "*.blob.upstash.io")
    assert cfg.armazenamento_dir == Path(tmp_path)
    assert (cfg.requisicoes_por_minuto, cfg.timeout_download_s) == (30.0, 2.5)


def test_do_ambiente_minimo():
    # Arrange / Act
    cfg = Configuracao.do_ambiente({"JWT_SECRET": SEGREDO.decode()})
    # Assert
    assert cfg.cors_origens == () and cfg.hosts_blob == () and cfg.armazenamento_dir is None


@pytest.mark.parametrize(
    "env",
    [
        {},
        {"JWT_SECRET": "curto"},
        {"JWT_SECRET": SEGREDO.decode(), "CORS_ALLOWED_ORIGINS": "*"},
        {"JWT_SECRET": SEGREDO.decode(), "ALLOWED_BLOB_HOSTS": "*.io"},
        {"JWT_SECRET": SEGREDO.decode(), "ALLOWED_BLOB_HOSTS": "https://fotos.aipcell.test"},
        {"JWT_SECRET": SEGREDO.decode(), "QR_STORAGE_DIR": "x"},
        {"JWT_SECRET": SEGREDO.decode(), "ALLOWED_BLOB_HOSTS": "fotos.aipcell.test",
         "QR_STORAGE_DIR": "x", "QR_PUBLIC_BASE_URL": "https://outro.test"},
        {"JWT_SECRET": SEGREDO.decode(), "ALLOWED_BLOB_HOSTS": "fotos.aipcell.test",
         "QR_STORAGE_DIR": "x", "QR_PUBLIC_BASE_URL": "https://fotos.aipcell.test/sub"},
        {"JWT_SECRET": SEGREDO.decode(), "ALLOWED_BLOB_HOSTS": "fotos.aipcell.test",
         "QR_STORAGE_DIR": "x", "QR_PUBLIC_BASE_URL": "http://fotos.aipcell.test"},
        {"JWT_SECRET": SEGREDO.decode(), "QR_RATE_LIMIT_PER_MINUTE": "muito"},
        {"JWT_SECRET": SEGREDO.decode(), "QR_RATE_LIMIT_PER_MINUTE": "0"},
    ],
    ids=["sem-segredo", "segredo-curto", "cors-curinga", "curinga-sem-ponto", "host-com-esquema",
         "dir-sem-url", "url-fora-dos-hosts", "url-com-caminho", "url-http", "limite-texto", "limite-zero"],
)
def test_configuracao_invalida(env):
    # Arrange / Act / Assert
    with pytest.raises(ConfiguracaoInvalida):
        Configuracao.do_ambiente(env)


def test_parse_hosts_ignora_vazios_e_repetidos():
    # Arrange / Act
    hosts = parse_hosts(" a.test, ,A.TEST,*.b.test ")
    # Assert
    assert hosts == ("a.test", "*.b.test")


class Relogio:
    def __init__(self) -> None:
        self.agora = 1000.0

    def __call__(self) -> float:
        return self.agora


def test_limitador_bloqueia_e_recarrega():
    # Arrange
    relogio = Relogio()
    limitador = LimitadorTaxa(2, relogio)
    # Act
    resultados = [limitador.permitir("u1"), limitador.permitir("u1"), limitador.permitir("u1")]
    relogio.agora += 30
    depois = limitador.permitir("u1")
    # Assert
    assert resultados == [True, True, False]
    assert depois is True


def test_limitador_separa_usuarios_e_limpa_baldes_antigos():
    # Arrange
    relogio = Relogio()
    limitador = LimitadorTaxa(1, relogio)
    limitador.permitir("u1")
    # Act
    outro = limitador.permitir("u2")
    relogio.agora += 700
    limitador.permitir("u3")
    # Assert
    assert outro is True
    assert len(limitador) == 1


def test_limitador_recusa_limite_nao_positivo():
    # Arrange / Act / Assert
    with pytest.raises(ValueError):
        LimitadorTaxa(0)
