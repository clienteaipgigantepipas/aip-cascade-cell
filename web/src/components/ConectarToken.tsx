"use client";

import { useState, type FormEvent } from "react";

import { motivoTokenInvalido, normalizarToken } from "@/lib/authToken";

interface Props {
  aoConectar: (token: string) => Promise<string | null>;
  aviso?: string | undefined;
}

/** Paste the JWT from cmd/mint-token. The queue keeps working while logged out. */
export default function ConectarToken({ aoConectar, aviso }: Props) {
  const [token, setToken] = useState("");
  const [erro, setErro] = useState("");
  const [validando, setValidando] = useState(false);

  async function enviar(e: FormEvent) {
    e.preventDefault();
    const t = normalizarToken(token);
    const invalido = motivoTokenInvalido(t);
    if (invalido) {
      setErro(invalido);
      return;
    }
    setValidando(true);
    const motivo = await aoConectar(t);
    setValidando(false);
    if (motivo) setErro(motivo);
    else setToken("");
  }

  return (
    <form onSubmit={(e) => void enviar(e)} className="mx-auto max-w-md space-y-4 rounded-3xl border border-slate-200 bg-white p-6 shadow-sm">
      <div>
        <h2 className="text-lg font-semibold">Entrar no balcão</h2>
        <p className="text-sm text-slate-500">Cole o token de acesso. As capturas guardadas no aparelho continuam na fila.</p>
      </div>
      {aviso && <p className="rounded-xl bg-violet-50 px-3 py-2 text-sm text-violet-800">{aviso}</p>}
      <label className="block space-y-1.5">
        <span className="text-sm font-semibold">Token de acesso</span>
        <input
          type="password"
          autoComplete="off"
          className="campo font-mono"
          value={token}
          onChange={(e) => setToken(e.target.value)}
          aria-invalid={erro ? true : undefined}
          placeholder="eyJhbGciOi..."
        />
      </label>
      {erro && (
        <p role="alert" className="text-sm text-rose-600">
          {erro}
        </p>
      )}
      <button type="submit" disabled={validando} className="alvo-toque w-full rounded-2xl bg-marca-700 py-3 font-semibold text-white disabled:opacity-60">
        {validando ? "Validando..." : "Entrar"}
      </button>
    </form>
  );
}
