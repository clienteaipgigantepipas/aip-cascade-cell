"""Token bucket por usuario (sub do JWT), como o RateLimiter do gateway Go."""

from __future__ import annotations

import threading
import time
from collections.abc import Callable

TTL_BALDE_S = 600.0


class BaldeTokens:
    def __init__(self, capacidade: float, por_segundo: float, agora: float):
        self.capacidade = capacidade
        self.tokens = capacidade
        self.por_segundo = por_segundo
        self.ultimo = agora

    def permitir(self, agora: float) -> bool:
        decorrido = agora - self.ultimo
        if decorrido > 0:
            self.tokens = min(self.capacidade, self.tokens + decorrido * self.por_segundo)
            self.ultimo = agora
        if self.tokens >= 1:
            self.tokens -= 1
            return True
        return False


class LimitadorTaxa:
    def __init__(self, por_minuto: float, relogio: Callable[[], float] = time.monotonic):
        if por_minuto <= 0:
            raise ValueError("limite por minuto precisa ser positivo")
        self._capacidade = por_minuto
        self._por_segundo = por_minuto / 60.0
        self._relogio = relogio
        self._baldes: dict[str, tuple[BaldeTokens, float]] = {}
        self._trava = threading.Lock()
        self._ultima_limpeza = relogio()

    def permitir(self, chave: str) -> bool:
        agora = self._relogio()
        with self._trava:
            if agora - self._ultima_limpeza >= 60:
                self._baldes = {k: v for k, v in self._baldes.items() if agora - v[1] < TTL_BALDE_S}
                self._ultima_limpeza = agora
            balde = self._baldes.get(chave, (None, 0.0))[0] or BaldeTokens(self._capacidade, self._por_segundo, agora)
            self._baldes[chave] = (balde, agora)
            return balde.permitir(agora)

    def __len__(self) -> int:
        return len(self._baldes)
