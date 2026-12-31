"use client";

import { useEffect, useState, type FormEvent } from "react";

import { desativarConfigGoogle, lerConfigGoogle, salvarConfigGoogle, type ConfigGoogle } from "@/lib/api";

/** Admin only: connect the Google spreadsheet (credential is encrypted by the API). */
export default function PainelGoogle({ token }: { token: string }) {
  const [cfg, setCfg] = useState<ConfigGoogle>();
  const [id, setId] = useState("");
  const [cred, setCred] = useState("");
  const [msg, setMsg] = useState<{ tipo: "ok" | "erro"; texto: string }>();
  const [ocupado, setOcupado] = useState(false);

  useEffect(() => {
    lerConfigGoogle(token)
      .then(setCfg)
      .catch(() => setCfg(undefined));
  }, [token]);

  async function salvar(e: FormEvent) {
    e.preventDefault();
    setOcupado(true);
    setMsg(undefined);
    try {
      setCfg(await salvarConfigGoogle(token, id.trim(), cred));
      setCred("");
      setMsg({ tipo: "ok", texto: "Planilha conectada. As abas que faltavam foram criadas." });
    } catch (err) {
      setMsg({ tipo: "erro", texto: err instanceof Error ? err.message : "Falha ao salvar." });
    } finally {
      setOcupado(false);
    }
  }

  async function desligar() {
    setOcupado(true);
    try {
      await desativarConfigGoogle(token);
      setCfg({ habilitado: false });
      setMsg({ tipo: "ok", texto: "Google Sheets desligado." });
    } catch (err) {
      setMsg({ tipo: "erro", texto: err instanceof Error ? err.message : "Falha ao desligar." });
    } finally {
      setOcupado(false);
    }
  }

  return (
    <details className="rounded-3xl border border-slate-200 bg-white p-4 shadow-sm sm:p-6">
      <summary className="alvo-toque flex cursor-pointer items-center justify-between font-semibold">
        Planilha do Google (admin)
        <span className={`rounded-full px-2.5 py-1 text-xs ${cfg?.habilitado ? "bg-emerald-100 text-emerald-800" : "bg-slate-100 text-slate-600"}`}>
          {cfg?.habilitado ? `Conectada · ${cfg.spreadsheet_id ?? ""}` : "Não conectada"}
        </span>
      </summary>
      <form onSubmit={(e) => void salvar(e)} className="mt-4 space-y-4">
        <label className="block space-y-1.5">
          <span className="text-sm font-semibold">ID da planilha</span>
          <input className="campo font-mono" value={id} onChange={(e) => setId(e.target.value)} placeholder="1AbC...xyz (o trecho entre /d/ e /edit)" required />
        </label>
        <label className="block space-y-1.5">
          <span className="text-sm font-semibold">JSON da conta de serviço</span>
          <textarea className="campo min-h-28 font-mono text-xs" value={cred} onChange={(e) => setCred(e.target.value)} placeholder='{"client_email": "...", "private_key": "..."}' required />
        </label>
        <p className="text-xs text-slate-500">Compartilhe a planilha com o e-mail da conta de serviço como editor antes de salvar.</p>
        {msg && (
          <p role={msg.tipo === "erro" ? "alert" : "status"} className={`text-sm ${msg.tipo === "erro" ? "text-rose-600" : "text-emerald-700"}`}>
            {msg.texto}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <button type="submit" disabled={ocupado} className="alvo-toque rounded-xl bg-marca-700 px-4 py-2 text-sm font-semibold text-white disabled:opacity-60">
            Testar e salvar
          </button>
          {cfg?.habilitado && (
            <button type="button" disabled={ocupado} onClick={() => void desligar()} className="alvo-toque rounded-xl border border-rose-300 px-4 py-2 text-sm font-semibold text-rose-700 disabled:opacity-60">
              Desligar
            </button>
          )}
        </div>
      </form>
    </details>
  );
}
