#!/bin/sh
# migrate -> api + worker. Se um dos dois cair, derruba o outro e sai com erro
# (o Railway reinicia o container). Comando proprio (ex.: /app/mint-token ...) roda direto.
set -eu

if [ "$#" -gt 0 ]; then
  exec "$@"
fi

/app/migrate

/app/api &
api=$!
/app/worker &
worker=$!

parar() {
  trap - INT TERM
  kill "$api" "$worker" 2>/dev/null || true
  wait "$api" 2>/dev/null || true
  wait "$worker" 2>/dev/null || true
}
trap 'parar; exit 0' INT TERM

# busybox sh nao tem "wait -n": vigia os dois processos
while kill -0 "$api" 2>/dev/null && kill -0 "$worker" 2>/dev/null; do
  sleep 2
done
echo "api ou worker parou inesperadamente; encerrando o container" >&2
parar
exit 1
