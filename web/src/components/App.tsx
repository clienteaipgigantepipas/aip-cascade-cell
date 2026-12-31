"use client";

import { useCallback, useEffect, useMemo, useState } from "react";

import { tokenDeDesenvolvimento, verificarToken } from "@/lib/api";
import { apagarToken, lerTokenValido, papeisDoToken, salvarToken, temPapel } from "@/lib/authToken";
import { NOME_LOJA } from "@/lib/config";
import { CATEGORIAS } from "@/lib/contracts/catalogo";
import {
  EVENTO_AUTENTICACAO,
  EVENTO_SINCRONIZADA,
  enfileirarCaptura,
  limparEtiquetasLocais,
  reconciliarEtiquetas,
  registrarSyncOnline,
  sincronizarFila,
} from "@/lib/fila/sync";
import { useFila, useOnline } from "@/lib/fila/useFila";
import type { Codificador } from "@/lib/imagem";
import type { Rascunho } from "@/lib/rascunho";

import CapturaForm, { ID_FORM } from "./CapturaForm";
import ConectarToken from "./ConectarToken";
import { IconeCamera, IconeFila, IconeNuvem, IconeSemNuvem } from "./icones";
import PainelFila from "./PainelFila";
import PainelGoogle from "./PainelGoogle";
import PreviewEtiqueta from "./PreviewEtiqueta";
import SeletorCategoria from "./SeletorCategoria";
import TabelaHistorico from "./TabelaHistorico";

interface Props {
  codificador?: Codificador;
  /** dev: ask the Go API for a loopback token when none is stored */
  tokenDev?: boolean;
}

export default function App({ codificador, tokenDev = process.env.NODE_ENV !== "production" }: Props) {
  const [token, setToken] = useState<string | null>(null);
  const [pronto, setPronto] = useState(false);
  const [aviso, setAviso] = useState<string>();
  const [categoria, setCategoria] = useState(CATEGORIAS[0]!.slug);
  const [pendenteId, setPendenteId] = useState<string>();
  const [versaoHistorico, setVersaoHistorico] = useState(0);
  const [mensagem, setMensagem] = useState<string>();
  const { itens, ultima } = useFila();
  const online = useOnline();
  const categorias = useMemo(() => {
    const papeis = token ? papeisDoToken(token) : [];
    const podeProduto = !token || papeis.includes("operador") || papeis.includes("admin");
    return podeProduto ? CATEGORIAS : CATEGORIAS.filter((c) => c.tipo === "OS");
  }, [token]);

  // stored token, or the development one
  useEffect(() => {
    let vivo = true;
    const salvo = lerTokenValido();
    if (salvo) {
      setToken(salvo);
      setPronto(true);
      return;
    }
    if (!tokenDev) {
      setPronto(true);
      return;
    }
    void tokenDeDesenvolvimento().then((t) => {
      if (!vivo) return;
      if (t) {
        salvarToken(t);
        setToken(t);
      }
      setPronto(true);
    });
    return () => {
      vivo = false;
    };
  }, [tokenDev]);

  const sair = useCallback((motivo?: string) => {
    apagarToken();
    setToken(null);
    setAviso(motivo);
  }, []);

  // manual logout also takes the printed labels off this device
  const sairDoAparelho = useCallback(() => {
    void limparEtiquetasLocais().catch(() => undefined);
    sair();
  }, [sair]);

  const expirou = useCallback(() => sair("Sua sessão expirou. Entre de novo: as capturas pendentes continuam guardadas."), [sair]);

  // cached labels follow the server: a capture removed there leaves this device too
  useEffect(() => {
    if (!token) return;
    const conferir = () => {
      if (document.visibilityState === "visible") void reconciliarEtiquetas(token).catch(() => 0);
    };
    conferir();
    window.addEventListener("online", conferir);
    document.addEventListener("visibilitychange", conferir);
    return () => {
      window.removeEventListener("online", conferir);
      document.removeEventListener("visibilitychange", conferir);
    };
  }, [token]);

  // sync while logged in; 401 pauses it until a new token
  useEffect(() => {
    if (!token) return;
    const parar = registrarSyncOnline({ token });
    window.addEventListener(EVENTO_AUTENTICACAO, expirou);
    const aoSincronizar = () => setVersaoHistorico((v) => v + 1);
    window.addEventListener(EVENTO_SINCRONIZADA, aoSincronizar);
    return () => {
      parar();
      window.removeEventListener(EVENTO_AUTENTICACAO, expirou);
      window.removeEventListener(EVENTO_SINCRONIZADA, aoSincronizar);
    };
  }, [token, expirou]);

  // Alt+1..7 chooses among the visible tabs
  useEffect(() => {
    const tecla = (e: KeyboardEvent) => {
      if (!e.altKey || e.ctrlKey || e.metaKey) return;
      const c = categorias[Number.parseInt(e.key, 10) - 1];
      if (c) {
        e.preventDefault();
        setCategoria(c.slug);
      }
    };
    window.addEventListener("keydown", tecla);
    return () => window.removeEventListener("keydown", tecla);
  }, [categorias]);

  // service worker (app shell offline) only in production builds
  useEffect(() => {
    if (process.env.NODE_ENV === "production" && "serviceWorker" in navigator) {
      void navigator.serviceWorker.register("/sw.js").catch(() => undefined);
    }
  }, []);

  async function conectar(t: string): Promise<string | null> {
    const motivo = await verificarToken(t);
    if (motivo) return motivo;
    salvarToken(t);
    setAviso(undefined);
    setToken(t);
    return null;
  }

  async function salvar(r: Rascunho, fotos: Blob[]) {
    const item = await enfileirarCaptura(r, fotos);
    setPendenteId(item.id);
    setMensagem(online ? "Guardado. Enviando para a planilha..." : "Guardado no aparelho. Envia quando a internet voltar.");
  }

  const pendente = itens.find((i) => i.id === pendenteId);
  const catAtual = categorias.some((c) => c.slug === categoria) ? categoria : categorias[0]!.slug;
  const pendentes = itens.length;

  return (
    <div className="min-h-dvh">
      <header className="sticky top-0 z-20 border-b border-slate-200 bg-white/90 backdrop-blur supports-[backdrop-filter]:bg-white/75">
        <div className="mx-auto flex max-w-7xl items-center justify-between gap-3 px-4 py-3 lg:px-8">
          <div className="flex min-w-0 items-center gap-3">
            <img src="/icons/icone-192.png" alt="" className="size-9 rounded-xl" />
            <div className="min-w-0">
              <h1 className="truncate text-base font-bold leading-tight sm:text-lg">{NOME_LOJA}</h1>
              <p className="hidden text-xs text-slate-500 sm:block">Balcão · acessórios e assistência técnica</p>
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <span
              role="status"
              aria-live="polite"
              className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-semibold ${online ? "bg-emerald-100 text-emerald-800" : "bg-amber-100 text-amber-900"}`}
            >
              {online ? <IconeNuvem className="size-4" /> : <IconeSemNuvem className="size-4" />}
              {online ? "Online" : "Offline"}
            </span>
            {pendentes > 0 && (
              <a href="#fila" className="hidden items-center gap-1.5 rounded-full bg-slate-900 px-2.5 py-1 text-xs font-semibold text-white sm:inline-flex">
                <IconeFila className="size-4" /> {pendentes} na fila
              </a>
            )}
            {token && (
              <button type="button" onClick={sairDoAparelho} className="alvo-toque rounded-xl px-2 text-sm text-slate-600 hover:bg-slate-100">
                Sair
              </button>
            )}
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-7xl space-y-6 px-4 pt-4 pb-32 sm:pt-6 lg:px-8 lg:pb-12">
        {pronto && !token && <ConectarToken aoConectar={conectar} aviso={aviso} />}

        <SeletorCategoria valor={catAtual} aoMudar={setCategoria} categorias={categorias} />

        <div className="lg:grid lg:grid-cols-[minmax(0,1fr)_minmax(320px,400px)] lg:items-start lg:gap-8 [&>*]:min-w-0">
          <CapturaForm categoria={catAtual} aoSalvar={salvar} {...(codificador ? { codificador } : {})} />
          <aside className="mt-6 space-y-4 lg:sticky lg:top-24 lg:mt-0">
            {mensagem && (
              <p role="status" className="rounded-2xl bg-marca-50 px-4 py-3 text-sm text-marca-900">
                {mensagem}
              </p>
            )}
            <PreviewEtiqueta etiqueta={ultima} pendente={pendente} />
          </aside>
        </div>

        <div className="grid gap-6 2xl:grid-cols-2 [&>*]:min-w-0">
          <PainelFila itens={itens} online={online} aoSincronizar={() => token && void sincronizarFila({ token, forcar: true })} />
          {token && <TabelaHistorico token={token} versao={versaoHistorico} aoExpirar={expirou} />}
        </div>

        {token && temPapel(token, "admin") && <PainelGoogle token={token} />}
      </main>

      {/* one-hand action bar (phones and tablets) */}
      <nav aria-label="Ações rápidas" className="fixed inset-x-0 bottom-0 z-30 border-t border-slate-200 bg-white/95 px-4 pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] backdrop-blur lg:hidden">
        <div className="mx-auto flex max-w-xl items-center gap-3">
          <a href="#fila" aria-label={`Fila offline: ${pendentes}`} className="alvo-toque relative flex items-center justify-center rounded-2xl border border-slate-300 bg-white text-slate-700">
            <IconeFila className="size-6" />
            {pendentes > 0 && <span className="absolute -top-1.5 -right-1.5 min-w-5 rounded-full bg-acento px-1 text-center text-xs font-bold text-slate-900">{pendentes}</span>}
          </a>
          <label htmlFor="camera-captura" className="alvo-toque flex size-14 shrink-0 cursor-pointer items-center justify-center rounded-full bg-slate-900 text-white shadow-lg" aria-label="Fotografar">
            <IconeCamera className="size-7" />
          </label>
          <button type="submit" form={ID_FORM} className="alvo-toque min-h-14 flex-1 rounded-2xl bg-marca-700 text-base font-semibold text-white shadow-md shadow-marca-900/20 active:bg-marca-900">
            Salvar e gerar QR
          </button>
        </div>
      </nav>
    </div>
  );
}
