"use client";

import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";

import { ESTADOS_PRODUTO, LIMITES, SERVICOS_OS, categoriaPorSlug } from "@/lib/contracts/catalogo";
import type { Codificador } from "@/lib/imagem";
import { errosPorCampo, paraCentavos, rascunhoVazio, validarRascunho, type Rascunho } from "@/lib/rascunho";

import CampoFotos from "./CampoFotos";

export const ID_FORM = "form-captura";

const PREFIXO_SKU: Record<string, string> = {
  fones: "FON",
  carregadores_fontes: "CAR",
  carregadores_wireless: "WIR",
  capas_protecao: "CAP",
  adaptadores: "ADP",
  acessorios_gerais: "ACS",
  assistencia_tecnica: "OS",
};

/** Short, readable code: prefix + time in base 36 (e.g. FON-M5X2K9). */
export function sugerirSku(categoria: string, agora = Date.now()): string {
  return `${PREFIXO_SKU[categoria] ?? "ITM"}-${agora.toString(36).toUpperCase().slice(-6)}`;
}

interface Props {
  categoria: string;
  aoSalvar: (r: Rascunho, fotos: Blob[]) => Promise<void>;
  codificador?: Codificador;
}

function Campo({ id, rotulo, erro, dica, children, className = "" }: { id: string; rotulo: string; erro?: string | undefined; dica?: string; children: ReactNode; className?: string }) {
  return (
    <div className={`space-y-1.5 ${className}`}>
      <label htmlFor={id} className="block text-sm font-semibold text-slate-800">
        {rotulo}
      </label>
      {children}
      {erro ? (
        <p id={`${id}-erro`} className="text-sm text-rose-600">
          {erro}
        </p>
      ) : (
        dica && <p className="text-xs text-slate-500">{dica}</p>
      )}
    </div>
  );
}

function Chips({ opcoes, valor, aoMudar, rotulo }: { opcoes: readonly { valor: string; nome: string }[]; valor: string; aoMudar: (v: string) => void; rotulo: string }) {
  return (
    <div role="radiogroup" aria-label={rotulo} className="flex flex-wrap gap-2">
      {opcoes.map((o) => {
        const ativo = o.valor === valor;
        return (
          <button
            key={o.valor}
            type="button"
            role="radio"
            aria-checked={ativo}
            onClick={() => aoMudar(ativo ? "" : o.valor)}
            className={`alvo-toque rounded-full border px-3.5 py-2 text-sm transition ${
              ativo ? "border-marca-700 bg-marca-700 font-semibold text-white" : "border-slate-300 bg-white text-slate-700 hover:border-marca-500"
            }`}
          >
            {o.nome}
          </button>
        );
      })}
    </div>
  );
}

export default function CapturaForm({ categoria, aoSalvar, codificador }: Props) {
  const id = useId();
  const cat = categoriaPorSlug(categoria);
  const ehOS = cat?.tipo === "OS";
  const [r, setR] = useState<Rascunho>(() => rascunhoVazio(categoria));
  const [fotos, setFotos] = useState<Blob[]>([]);
  const [preco, setPreco] = useState("");
  const [orcamento, setOrcamento] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const [falha, setFalha] = useState("");
  const [focarErro, setFocarErro] = useState(0);
  const formRef = useRef<HTMLFormElement>(null);

  // after a failed submit, focus the first invalid field in screen order
  useEffect(() => {
    if (focarErro > 0) formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus();
  }, [focarErro]);

  useEffect(() => {
    // New category: keep the location (same shelf/bench), clear the rest.
    setR((atual) => ({ ...rascunhoVazio(categoria), locacao: atual.locacao }));
    setErros({});
  }, [categoria]);

  const mudar = <K extends keyof Rascunho>(k: K, v: Rascunho[K]) => setR((a) => ({ ...a, [k]: v }));
  const mudarOS = <K extends keyof Rascunho["os"]>(k: K, v: Rascunho["os"][K]) => setR((a) => ({ ...a, os: { ...a.os, [k]: v } }));
  const ident = (campo: string) => `${id}-${campo.replace(/\./g, "-")}`;
  const aria = (campo: string) => (erros[campo] ? { "aria-invalid": true, "aria-describedby": `${ident(campo)}-erro` } : {});

  async function enviar(e?: FormEvent) {
    e?.preventDefault();
    if (salvando) return;
    setFalha("");
    const final: Rascunho = {
      ...r,
      precoCentavos: paraCentavos(preco),
      os: { ...r.os, orcamentoCentavos: paraCentavos(orcamento) },
    };
    if (ehOS && final.nome.trim() === "") {
      const servico = SERVICOS_OS.find((s) => s.codigo === final.os.servico)?.nome ?? "OS";
      final.nome = `${servico} ${final.os.aparelhoModelo}`.trim();
    }
    const lista = validarRascunho(final, fotos.length);
    if (preco.trim() !== "" && final.precoCentavos === null) lista.push({ campo: "preco_centavos", codigo: "invalido" });
    if (orcamento.trim() !== "" && final.os.orcamentoCentavos === null) lista.push({ campo: "os.orcamento_centavos", codigo: "invalido" });
    const porCampo = errosPorCampo(lista);
    setErros(porCampo);
    if (lista.length > 0) {
      setFocarErro((n) => n + 1);
      return;
    }
    setSalvando(true);
    try {
      await aoSalvar(final, fotos);
      setR((a) => ({ ...rascunhoVazio(categoria), locacao: a.locacao }));
      setFotos([]);
      setPreco("");
      setOrcamento("");
    } catch (err) {
      setFalha(err instanceof Error ? err.message : "Não foi possível guardar a captura.");
    } finally {
      setSalvando(false);
    }
  }

  function atalhos(e: KeyboardEvent) {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      void enviar();
    }
  }

  const estados = ESTADOS_PRODUTO.map((v) => ({ valor: v, nome: v.charAt(0) + v.slice(1).toLowerCase() }));
  const subcats = (cat?.subcategorias ?? []).map((s) => ({ valor: s, nome: s }));
  const servicos = SERVICOS_OS.map((s) => ({ valor: s.codigo, nome: s.nome }));

  return (
    <form ref={formRef} id={ID_FORM} noValidate onSubmit={(e) => void enviar(e)} onKeyDown={atalhos} aria-label={ehOS ? "Nova ordem de serviço" : "Novo produto"} className="space-y-6">
      <section className="space-y-5 rounded-3xl border border-slate-200 bg-white p-4 shadow-sm sm:p-6">
        <CampoFotos fotos={fotos} aoMudar={setFotos} erro={erros.fotos} {...(codificador ? { codificador } : {})} />
      </section>

      <section className="grid gap-5 rounded-3xl border border-slate-200 bg-white p-4 shadow-sm sm:grid-cols-2 sm:p-6">
        {ehOS ? (
          <>
            <div className="space-y-1.5 sm:col-span-2">
              <span className="block text-sm font-semibold text-slate-800">Serviço</span>
              <Chips rotulo="Serviço" opcoes={servicos} valor={r.os.servico} aoMudar={(v) => mudarOS("servico", v)} />
              {erros["os.servico"] && <p className="text-sm text-rose-600">{erros["os.servico"]}</p>}
            </div>
            <Campo id={ident("os-aparelho_modelo")} rotulo="Aparelho" erro={erros["os.aparelho_modelo"]} dica="Ex.: iPhone 13 / Tela">
              <input id={ident("os-aparelho_modelo")} className="campo" value={r.os.aparelhoModelo} onChange={(e) => mudarOS("aparelhoModelo", e.target.value)} maxLength={LIMITES.modeloMax} autoComplete="off" {...aria("os.aparelho_modelo")} />
            </Campo>
            <Campo id={ident("sku")} rotulo="Nº da OS" erro={erros.sku}>
              <div className="flex gap-2">
                <input id={ident("sku")} className="campo" value={r.sku} onChange={(e) => mudar("sku", e.target.value)} maxLength={LIMITES.skuMax} autoComplete="off" {...aria("sku")} />
                <button type="button" onClick={() => mudar("sku", sugerirSku(categoria))} className="alvo-toque shrink-0 rounded-xl border border-slate-300 px-3 text-sm font-medium text-slate-700 hover:bg-slate-50">
                  Gerar
                </button>
              </div>
            </Campo>
            <Campo id={ident("os-defeito")} rotulo="Defeito relatado" erro={erros["os.defeito"]} className="sm:col-span-2">
              <textarea id={ident("os-defeito")} className="campo min-h-24" value={r.os.defeito} onChange={(e) => mudarOS("defeito", e.target.value)} maxLength={LIMITES.defeitoMax} {...aria("os.defeito")} />
            </Campo>
            <Campo id={ident("os-cliente_nome")} rotulo="Cliente" erro={erros["os.cliente_nome"]}>
              <input id={ident("os-cliente_nome")} className="campo" value={r.os.clienteNome} onChange={(e) => mudarOS("clienteNome", e.target.value)} autoComplete="off" {...aria("os.cliente_nome")} />
            </Campo>
            <Campo id={ident("os-cliente_telefone")} rotulo="Telefone do cliente" erro={erros["os.cliente_telefone"]} dica="Na planilha sai mascarado.">
              <input id={ident("os-cliente_telefone")} className="campo" type="tel" inputMode="tel" value={r.os.clienteTelefone} onChange={(e) => mudarOS("clienteTelefone", e.target.value)} autoComplete="off" placeholder="(11) 98765-4321" {...aria("os.cliente_telefone")} />
            </Campo>
            <Campo id={ident("os-orcamento_centavos")} rotulo="Orçamento" erro={erros["os.orcamento_centavos"]}>
              <input id={ident("os-orcamento_centavos")} className="campo" inputMode="decimal" value={orcamento} onChange={(e) => setOrcamento(e.target.value)} placeholder="R$ 0,00" {...aria("os.orcamento_centavos")} />
            </Campo>
            <Campo id={ident("os-prazo")} rotulo="Prazo de entrega" erro={erros["os.prazo"]}>
              <input id={ident("os-prazo")} className="campo" type="date" value={r.os.prazo} onChange={(e) => mudarOS("prazo", e.target.value)} {...aria("os.prazo")} />
            </Campo>
            <Campo id={ident("nome")} rotulo="Descrição curta" erro={erros.nome} dica="Vazio = serviço + aparelho." className="sm:col-span-2">
              <input id={ident("nome")} className="campo" value={r.nome} onChange={(e) => mudar("nome", e.target.value)} maxLength={LIMITES.nomeMax} autoComplete="off" {...aria("nome")} />
            </Campo>
          </>
        ) : (
          <>
            <Campo id={ident("nome")} rotulo="Nome do produto" erro={erros.nome} className="sm:col-span-2">
              <input id={ident("nome")} className="campo" value={r.nome} onChange={(e) => mudar("nome", e.target.value)} maxLength={LIMITES.nomeMax} autoComplete="off" placeholder="Ex.: Fone TWS Pro" {...aria("nome")} />
            </Campo>
            {subcats.length > 0 && (
              <div className="space-y-1.5 sm:col-span-2">
                <span className="block text-sm font-semibold text-slate-800">Tipo</span>
                <Chips rotulo="Tipo" opcoes={subcats} valor={r.subcategoria} aoMudar={(v) => mudar("subcategoria", v)} />
              </div>
            )}
            <Campo id={ident("sku")} rotulo="SKU / código" erro={erros.sku}>
              <div className="flex gap-2">
                <input id={ident("sku")} className="campo" value={r.sku} onChange={(e) => mudar("sku", e.target.value)} maxLength={LIMITES.skuMax} autoComplete="off" {...aria("sku")} />
                <button type="button" onClick={() => mudar("sku", sugerirSku(categoria))} className="alvo-toque shrink-0 rounded-xl border border-slate-300 px-3 text-sm font-medium text-slate-700 hover:bg-slate-50">
                  Gerar
                </button>
              </div>
            </Campo>
            <Campo id={ident("modelo")} rotulo="Modelo compatível" erro={erros.modelo} dica="Ex.: iPhone 13 / Tela">
              <input id={ident("modelo")} className="campo" value={r.modelo} onChange={(e) => mudar("modelo", e.target.value)} maxLength={LIMITES.modeloMax} autoComplete="off" {...aria("modelo")} />
            </Campo>
            <div className="space-y-1.5">
              <span className="block text-sm font-semibold text-slate-800">Estado</span>
              <Chips rotulo="Estado" opcoes={estados} valor={r.estado} aoMudar={(v) => mudar("estado", v)} />
              {erros.estado && <p className="text-sm text-rose-600">{erros.estado}</p>}
            </div>
            <Campo id={ident("quantidade")} rotulo="Quantidade" erro={erros.quantidade}>
              <div className="flex items-center gap-2">
                <button type="button" aria-label="Diminuir quantidade" onClick={() => mudar("quantidade", Math.max(LIMITES.quantidadeMin, (r.quantidade ?? 1) - 1))} className="alvo-toque rounded-xl border border-slate-300 text-lg font-semibold">
                  −
                </button>
                <input
                  id={ident("quantidade")}
                  className="campo text-center"
                  inputMode="numeric"
                  value={r.quantidade ?? ""}
                  onChange={(e) => mudar("quantidade", e.target.value === "" ? null : Number.parseInt(e.target.value.replace(/\D/g, "") || "0", 10))}
                  {...aria("quantidade")}
                />
                <button type="button" aria-label="Aumentar quantidade" onClick={() => mudar("quantidade", Math.min(LIMITES.quantidadeMax, (r.quantidade ?? 0) + 1))} className="alvo-toque rounded-xl border border-slate-300 text-lg font-semibold">
                  +
                </button>
              </div>
            </Campo>
          </>
        )}
        <Campo id={ident("preco_centavos")} rotulo={ehOS ? "Valor do serviço" : "Preço de venda"} erro={erros.preco_centavos} {...(ehOS ? { dica: "Opcional: pode ficar em branco até fechar o serviço." } : {})}>
          <input id={ident("preco_centavos")} className="campo" inputMode="decimal" value={preco} onChange={(e) => setPreco(e.target.value)} placeholder="R$ 0,00" {...aria("preco_centavos")} />
        </Campo>
        <Campo id={ident("locacao")} rotulo={ehOS ? "Onde fica o aparelho" : "Locação"} erro={erros.locacao} dica={ehOS ? "Ex.: Bancada 1 / Gaveta 3" : "Ex.: Prateleira A2 (Fones)"}>
          <input id={ident("locacao")} className="campo" value={r.locacao} onChange={(e) => mudar("locacao", e.target.value)} maxLength={LIMITES.locacaoMax} autoComplete="off" {...aria("locacao")} />
        </Campo>
      </section>

      {falha && (
        <p role="alert" className="rounded-2xl bg-rose-50 px-4 py-3 text-sm text-rose-700">
          {falha}
        </p>
      )}

      <div className="hidden items-center justify-end gap-4 lg:flex">
        <span className="text-xs text-slate-500">
          <kbd className="rounded border border-slate-300 bg-white px-1.5 py-0.5">Ctrl</kbd> + <kbd className="rounded border border-slate-300 bg-white px-1.5 py-0.5">Enter</kbd> salva
        </span>
        <button type="submit" disabled={salvando} className="alvo-toque rounded-2xl bg-marca-700 px-8 py-3 font-semibold text-white shadow-md shadow-marca-900/20 transition hover:bg-marca-900 disabled:opacity-60">
          {salvando ? "Guardando..." : "Salvar e gerar QR"}
        </button>
      </div>
    </form>
  );
}
