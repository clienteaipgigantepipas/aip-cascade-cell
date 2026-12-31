"use client";

import { useCallback, useEffect, useState } from "react";

import { listarEtiquetas, listarFila, type Etiqueta, type ItemFila } from "./db";
import { EVENTO_FILA, EVENTO_SINCRONIZADA } from "./sync";

/** Queue and recent labels, reloaded on every queue event. */
export function useFila(): { itens: ItemFila[]; etiquetas: Etiqueta[]; ultima: Etiqueta | undefined; recarregar: () => Promise<void> } {
  const [itens, setItens] = useState<ItemFila[]>([]);
  const [etiquetas, setEtiquetas] = useState<Etiqueta[]>([]);
  const [ultima, setUltima] = useState<Etiqueta>();

  const recarregar = useCallback(async () => {
    const [f, e] = await Promise.all([listarFila(), listarEtiquetas()]);
    setItens(f);
    setEtiquetas(e);
  }, []);

  useEffect(() => {
    const aoMudar = () => void recarregar().catch(() => undefined);
    const aoSincronizar = (ev: Event) => {
      const d = (ev as CustomEvent<Etiqueta>).detail;
      if (d) setUltima(d);
    };
    aoMudar();
    window.addEventListener(EVENTO_FILA, aoMudar);
    window.addEventListener(EVENTO_SINCRONIZADA, aoSincronizar);
    return () => {
      window.removeEventListener(EVENTO_FILA, aoMudar);
      window.removeEventListener(EVENTO_SINCRONIZADA, aoSincronizar);
    };
  }, [recarregar]);

  return { itens, etiquetas, ultima: ultima ?? etiquetas[0], recarregar };
}

/** navigator.onLine, live. */
export function useOnline(): boolean {
  const [online, setOnline] = useState(true);
  useEffect(() => {
    const atualizar = () => setOnline(navigator.onLine);
    atualizar();
    window.addEventListener("online", atualizar);
    window.addEventListener("offline", atualizar);
    return () => {
      window.removeEventListener("online", atualizar);
      window.removeEventListener("offline", atualizar);
    };
  }, []);
  return online;
}
