---
grafo: aip-cascade-cell
versao: 1
gerado_em: 2026-12-31
escopo: arquitetura, dados, deploy, falhas e manutencao
familia: captura-de-balcao (PWA offline -> API Go + outbox -> worker -> Google Sheets; qr-service Python; Upstash Blob)
reutilizavel_para: outros projetos da mesma familia hospedados para clientes (troque os nos marcados [VARIA])
---

# Graph RAG: AIP-CASCADE-CELL

Base de conhecimento em grafo para manter este projeto e os outros da mesma família.

## 0. Como usar este arquivo

**Formato para ingestão (Graph RAG)**
- Cada bloco `### <id>` é **um nó e também um chunk**. O `id` é estável e o resto do arquivo aponta para ele.
- A primeira linha de cada nó é uma lista de atributos: `tipo`, `camada`, `arquivo`, `varia`.
- As **arestas** estão na seção 9 como triplas `origem | relação | destino`. Os nós também citam vizinhos inline como `→ [[id]]`.
- `varia: sim` (marcado **[VARIA]**) quer dizer que o valor muda de cliente para cliente. `varia: nao` é invariante da família: não mude sem motivo.
- Chunking sugerido: corte em `### `. Mantenha o cabeçalho `## seção` como metadado do chunk.

**Para uma pessoa, ordem de leitura:**
1. §1 Mapa
2. §6 Falhas (sintoma → causa → correção)
3. §7 Runbooks
4. §8 Checklist para outro cliente

**Tipos de nó:** `servico`, `componente`, `armazenamento`, `tabela`, `variavel`, `fluxo`, `estado`, `invariante`, `falha`, `runbook`, `log`.

---

## 1. Mapa (visão geral)

```mermaid
flowchart LR
  subgraph Celular
    PWA[web: Next.js PWA<br/>fila IndexedDB]
  end
  subgraph Vercel
    UP[/api/upload/]
    RW[rewrites /api/v1 e /qr]
  end
  subgraph Railway
    API[captura: cmd/api]
    WK[captura: cmd/worker]
    QR[qr-service: FastAPI + Pillow]
  end
  BLOB[(Upstash Blob<br/>captures/uuid/...)]
  PG[(Neon Postgres<br/>capturas + outbox)]
  GS[(Google Sheets<br/>7 abas)]

  PWA -->|foto| UP --> BLOB
  PWA -->|1a foto + dados| RW --> QR
  PWA -->|qrcode.png| UP
  PWA -->|POST captura + X-Idempotency-Key + X-Captured-At| RW --> API
  API -->|1 transacao: capturas + outbox_events + NOTIFY| PG
  WK -->|LISTEN drain_kick / poll 2s| PG
  WK -->|append-only RAW, idempotente pela foto 1| GS
```

**Resumo em uma frase:** o celular grava a captura **antes** de usar a rede. Depois sobe as fotos, gera e sobe o QR e faz um POST idempotente. A API grava a captura e o evento na **mesma transação**. O worker drena o outbox para a planilha, que é um **dado derivado** e pode ser reconstruída a partir do banco.

---

## 2. Serviços

### svc-web
`tipo: servico · camada: borda · arquivo: web/ · hospedagem: Vercel · varia: nao`

Next.js 16, PWA instalável, no celular e no caixa. Contém:
- o formulário de captura (→ [[cmp-captura-form]]);
- a fila offline (→ [[cmp-fila-pwa]]);
- o preview e a impressão da etiqueta;
- o histórico (→ [[tbl-capturas]] via `GET /api/v1/capturas`). Enquanto houver item "Indo p/ planilha", ele se atualiza sozinho: a cada 3 s, a cada 30 s depois de 2 min, e pausa com a aba escondida (`components/TabelaHistorico.tsx`);
- o painel admin do Google (→ [[cmp-painel-google]]);
- as etiquetas guardadas no aparelho (IndexedDB, até 30, para reimprimir sem internet). Ao entrar, ao voltar para a aba e ao voltar a rede, o app confere com `GET /api/v1/capturas/existentes` e apaga as etiquetas cujas capturas sumiram do servidor. Só apaga com uma resposta clara da API. **"Sair"** apaga as etiquetas, mas **não** a fila de envio.

O navegador só conversa com a Vercel, na **mesma origem**: `next.config.ts` repassa `/api/v1/*` para [[svc-api]] e `/qr/*` para [[svc-qr]]. Por isso não há CORS em produção.

A rota própria `/api/upload` (→ [[cmp-upload-route]]) assina os envios para o [[sto-blob]].

### svc-api
`tipo: servico · camada: dominio · arquivo: cmd/api/main.go · hospedagem: Railway (container "captura") · varia: nao`

API HTTP em Go. Roda no mesmo container que [[svc-worker]] (→ [[cmp-entrypoint]]). Rotas principais:

| Rota | Quem acessa | O que faz |
|---|---|---|
| `POST /api/v1/capturas` (alias `POST /captura`) | operador / técnico / admin | valida pelo contrato e grava [[tbl-capturas]] + [[tbl-outbox]] numa transação. Responde 201, **409 = já existe (sucesso idempotente)** ou 400 com `erros[]` |
| `GET /api/v1/capturas?categoria=&limite=&antes=` | todos | histórico |
| `GET /api/v1/capturas/existentes?ids=` | todos | quais `request_id` (até 50) ainda existem. O PWA usa para apagar as etiquetas locais de capturas removidas |
| `GET /api/v1/abas` | todos | abas e categorias |
| `GET/PUT/DELETE /api/v1/google-spreadsheet-config` | admin | config do Google (→ [[tbl-google-config]]) |
| `POST /api/v1/drain/kick` | admin | drena a fila agora |
| `POST/GET /api/internal/drain` | `CRON_SECRET` | acionador reserva |
| `GET /api/internal/dead-events` e `POST .../requeue` | `CRON_SECRET` | lista e reenfileira eventos DEAD |
| `GET /health`, `GET /health/live` | público | saúde |
| `POST /api/v1/presign`, `/api/v1/dev/token` | **só com `DEV_MODE=true`** | upload e token de desenvolvimento |

Ao subir, a API roda [[cmp-importar-google]].

### svc-worker
`tipo: servico · camada: dominio · arquivo: cmd/worker/main.go, internal/drain/ · hospedagem: Railway (container "captura") · varia: nao`

Laço contínuo: uma passada a cada `WORKER_POLL_INTERVAL` (2 s). Também acorda na hora com `LISTEN drain_kick`, que a API dispara no commit.

Cada passada tem um **prazo de 3 min**. A passada:
1. reivindica um lote de até 10 eventos (`SKIP LOCKED` + lease de 5 min);
2. pega a trava de escrita (→ [[tbl-write-leases]]);
3. abre a planilha (→ [[cmp-resolvedor]]);
4. **lê cada aba uma vez por lote**;
5. para cada evento, procura a foto 1 na coluna H (idempotência) e grava a próxima linha vazia.

Regras de falha:
- **Planilha indisponível:** adia 30 s **sem gastar tentativa**.
- **Erro do evento:** tentativa +1. Na 8ª, o evento vira `DEAD` (→ [[est-outbox]]).

Logs: [[log-worker]].

### svc-qr
`tipo: servico · camada: derivacao · arquivo: qr-service/app/ · hospedagem: Railway (container "qr-service") · varia: nao`

FastAPI + Pillow. Expõe `POST /qr/generate` (multipart) e `GET /health`.

É uma **função pura**: recebe a 1ª foto e os dados e devolve um PNG com a etiqueta (`mode=label`) ou só o QR (`qr_only`). O QR aponta para a URL da foto 1.

Limites e validação:
- confere o tipo real pelo início do arquivo (só JPEG/PNG);
- foto de até 2 MiB, corpo de até 2 MiB + 32 KiB, até 50 MP;
- aplica `exif_transpose` e reduz o lado para 1024 px.

Não guarda nada: o PWA sobe o PNG no [[sto-blob]]. Auth: o mesmo JWT da API. Limite: `QR_RATE_LIMIT_PER_MINUTE` por usuário.

---

## 3. Armazenamento e tabelas

### sto-postgres
`tipo: armazenamento · provedor: Neon · varia: sim [VARIA: projeto/branch por cliente]`

**Fonte da verdade.** Use a conexão **direta** (host sem `-pooler`, `sslmode=require`) para manter o `LISTEN`. Atrás de pooler também funciona, só mais devagar: o worker passa a depender do poll de 2 s.

As migrations rodam sozinhas no start (→ [[cmp-entrypoint]]) e são embutidas no binário (`migrations/embed.go`).

Atenção: o worker consulta o banco a cada 2 s, então a compute do Neon **nunca suspende**.

### sto-blob
`tipo: armazenamento · provedor: Upstash Blob · varia: sim [VARIA: bucket por cliente]`

Objetos **imutáveis** em `captures/<uuid>/<nome>`. Cada envio usa uma chave nova; nada é sobrescrito. O bucket precisa ser **público**, porque o QR aponta para a URL da foto.

O token `UPSTASH_BLOB_TOKEN` fica **só na Vercel**. Os hosts precisam estar em `ALLOWED_BLOB_HOSTS` na API e no qr-service.

### sto-sheets
`tipo: armazenamento · provedor: Google Sheets API · papel: dado derivado · varia: sim [VARIA: planilha por cliente]`

Tem 7 abas, uma por categoria (→ [[inv-contrato]]). Regras de escrita:
- **só acrescenta linhas** (append-only), em modo **RAW**;
- nunca reaproveita linha que já teve dado;
- buracos viram aviso `linha_vazia_no_meio` e não são preenchidos.

Colunas importantes:
- **H (índice 7):** foto 1, a chave de idempotência;
- **coluna 12:** "Capturado em", que usa [[tbl-capturas]]`.captured_at` e cai em `created_at` quando falta.

A escrita confere se a linha está vazia, grava e lê de volta.

Acesso: conta de serviço do Google, que precisa estar **compartilhada como Editor** na planilha.

### tbl-capturas
`tipo: tabela · arquivo: migrations/001, 007 · varia: nao`

Uma linha por captura. Colunas principais:
- `request_id UNIQUE`: gerado **no celular**;
- `payload JSONB`: a captura normalizada, só com URLs e nunca com bytes de imagem;
- `foto_principal_url`, `qr_code_url`;
- `status`: `PENDING` / `SYNCED` / `FAILED`;
- `created_at`: hora de chegada no servidor;
- `captured_at`: hora no celular, vinda do cabeçalho `X-Captured-At`. É nula em clientes antigos.

Regras `CHECK`:
- a categoria tem que estar entre as 7;
- o tipo é `OS` se e somente se a categoria for `assistencia_tecnica`;
- as URLs começam com `https://`.

### tbl-outbox
`tipo: tabela · arquivo: migrations/002 · varia: nao`

Tabela `outbox_events`: um evento por captura, com a aba de destino. É gravada na **mesma transação** de [[tbl-capturas]].

Campos: `status` (→ [[est-outbox]]), `retry_count`, `next_retry_at`, `lease_until` e `last_error`.

### est-outbox
`tipo: estado · arquivo: migrations/002, internal/repository/repositorio.go · varia: nao`

Estados de `outbox_events.status`:
- `PENDING`: na fila, aguardando `next_retry_at`;
- `PROCESSING`: reivindicado, com lease até `lease_until` (5 min). Se o lease vence, o evento volta para a fila;
- `PROCESSED`: a linha está na planilha, e [[tbl-capturas]]`.status` vira `SYNCED`;
- `DEAD`: atingiu `MaxTentativas = 8` falhas da captura, e `capturas.status` vira `FAILED`.

O adiamento por planilha indisponível volta para `PENDING` sem somar `retry_count`.

No app, o histórico mostra `PENDING` como **"Indo p/ planilha"**.

### tbl-audit
`tipo: tabela · arquivo: migrations/003 · varia: nao`

`audit_log` é **append-only, protegido por trigger**. Registra cada linha escrita: modo, aba, linha, valores e se ela já existia.

### tbl-sheet-tabs
`tipo: tabela · arquivo: migrations/004 · varia: nao`

`sheet_tabs`: as abas conhecidas por modo (`google` / `local`). A API recusa a captura com 400 se a aba da categoria não existir.

### tbl-google-config
`tipo: tabela · arquivo: migrations/005 · varia: sim`

`google_sheet_config` tem uma linha só (`id=1`) com `enabled`, `spreadsheet_id`, `ciphertext` e `key_version`.

A credencial fica cifrada em **AES-GCM**, com a chave derivada do **`JWT_SECRET`**. Consequência: **trocar o `JWT_SECRET` deixa a config ilegível** (→ [[fal-jwt-trocado]]). Mudanças disparam `NOTIFY spreadsheet_config_changed`.

### tbl-write-leases
`tipo: tabela · arquivo: migrations/006 · varia: nao`

`sheet_write_leases` tem uma linha por modo. É um `UPDATE` condicional (sem advisory lock), então funciona atrás de pooler.

Serve para **serializar** "ler a aba → achar a próxima linha → escrever" entre workers e a API.

---

## 4. Componentes internos

### cmp-fila-pwa
`tipo: componente · arquivo: web/src/lib/fila/{db,sync,useFila}.ts · varia: nao`

Fila offline em IndexedDB. As fotos são guardadas como bytes, porque o Safari perde Blobs.

**O que o envio faz (`enviarItem`):**
1. sobe a foto 1;
2. em paralelo, sobe as outras fotos e gera e sobe o QR;
3. faz o `POST` com os cabeçalhos `X-Idempotency-Key` e `X-Captured-At`.

O progresso (URLs já enviadas, PNG gerado) é salvo a cada passo, então uma nova tentativa nunca sobe nada duas vezes.

**Controle de concorrência:** uma passada por vez na aba (single-flight) e entre abas (Web Locks).

**Cada requisição tem um prazo:** 60 s, e 120 s para upload (→ [[cmp-http]]).

**Estados do item:**
- `PENDING`;
- `AUTH_REQUIRED`: o token expirou (401) e a fila para;
- `REJECTED`: erro de validação 4xx, nunca reenviado;
- `RETRY_EXHAUSTED`: esgotou as 8 tentativas, com espera crescente e aleatória (1 s × 2ⁿ, teto de 5 min).

**Na interface:**
- **"Sincronizar agora"** usa `forcar` e ignora a espera;
- **"Enviando…"** aparece enquanto o item sobe;
- a última falha aparece também em `PENDING`.

### cmp-http
`tipo: componente · arquivo: web/src/lib/http.ts · varia: nao`

`buscar()` tem um timeout com `AbortController` e `comPrazo()`. A função `classificar()` decide o tipo de falha:

| Resposta | Classificação |
|---|---|
| 401 | `autenticacao` |
| 0 (sem resposta), 408, 429, 5xx | `transitoria` |
| upload diferente de 413/415 | `transitoria` (URL assinada vencida) |
| outros 4xx | `permanente` |

### cmp-captura-form
`tipo: componente · arquivo: web/src/components/CapturaForm.tsx, CampoFotos.tsx, web/src/lib/imagem.ts · varia: nao`

Aceita de 1 a 3 fotos, só JPEG/PNG (conferido pelo início do arquivo). Fotos acima de 2 MiB ou maiores que 2048 px são recodificadas em JPEG com qualidade 0,85, depois 0,75 e depois 0,65.

Para decodificar, tenta em ordem: `createImageBitmap` com rotação do EXIF, depois sem opções, depois `<img>`. Isso resolve uma falha do Safari e do Android.

### cmp-upload-route
`tipo: componente · arquivo: web/src/app/api/upload/route.ts, web/src/lib/server/{upstashUploads,uploadAuth}.ts · varia: nao`

Handler do Upstash. Regras:
- JPEG/PNG de até 2 MiB;
- nome no padrão `^[A-Za-z0-9_-]{1,80}\.(jpg|jpeg|png)$`;
- chave `captures/<uuid>/<nome>`;
- auth por JWT HS256 com `exp` e `sub` e papel válido, usando o mesmo `JWT_SECRET`.

Sem `UPSTASH_BLOB_TOKEN`, a rota responde **503** (→ [[fal-upload-503]]).

### cmp-resolvedor
`tipo: componente · arquivo: internal/drain/resolvedor.go · varia: nao`

Lê [[tbl-google-config]], decifra, abre o Google e prepara as 7 abas (cria as que faltam e escreve os cabeçalhos). A conexão fica em cache até `updated_at` mudar.

Se a config estiver desligada, ausente ou ilegível, devolve erro e o worker **adia sem gastar tentativa**.

### cmp-importar-google
`tipo: componente · arquivo: cmd/api/main.go (importarGoogleDoAmbiente) · varia: nao`

Ao subir, a API olha `GOOGLE_SPREADSHEET_ID` + `GOOGLE_SA_JSON_B64`:

| Situação no banco | O que a API faz |
|---|---|
| sem config | verifica, cifra e salva |
| com config legível | ignora as variáveis (log `google_config_do_banco`) |
| com config habilitada mas **ilegível** com o segredo atual | **reimporta** as variáveis (log `google_config_ilegivel`). Se falhar, só registra `google_config_reimportar` no log, sem derrubar a API |

### cmp-entrypoint
`tipo: componente · arquivo: docker-entrypoint.sh, Dockerfile · varia: nao`

Sequência: `migrate` → `api &` + `worker &`. Se um dos dois cair, derruba o container, e o Railway reinicia. Um argumento próprio (por exemplo `/app/mint-token ...`) roda direto.

### cmp-painel-google
`tipo: componente · arquivo: web/src/components/PainelGoogle.tsx · varia: nao`

Só para admin. Salva o ID da planilha e o JSON da conta de serviço. Ao salvar, verifica a planilha, cifra a credencial com o `JWT_SECRET` atual e grava.

### cmp-mint-token
`tipo: componente · arquivo: cmd/mint-token · varia: nao`

Emite o JWT de cada operador, com os papéis `operador`, `tecnico` ou `admin`. É o único jeito de criar acesso em produção.

---

## 5. Variáveis de ambiente

### var-jwt-secret
`tipo: variavel · onde: Railway captura + Railway qr-service + Vercel · varia: sim · secreta`

Tem pelo menos 32 bytes e precisa ser **igual nos 3 lugares**. Ela faz duas coisas: valida os tokens e **é a chave da config do Google**.

Trocar o valor tem dois efeitos:
- invalida todos os tokens (útil quando um celular é perdido);
- deixa a config do Google ilegível (→ [[fal-jwt-trocado]]).

### var-upstash-token
`tipo: variavel · onde: Vercel (só servidor) · varia: sim · secreta`

`UPSTASH_BLOB_TOKEN`. **Nunca** em uma variável `NEXT_PUBLIC_*`, e nunca no Railway.

### var-allowed-blob-hosts
`tipo: variavel · onde: Railway captura + qr-service · varia: sim`

Só o host: sem `https://`, sem caminho e sem porta. Aceita curinga `*.sufixo`, separado por vírgula. Exemplo: `*.blob.upstash.io`.

### var-google
`tipo: variavel · onde: Railway captura · varia: sim · secreta`

`GOOGLE_SPREADSHEET_ID` + `GOOGLE_SA_JSON_B64`, a credencial em base64. **Mantenha as duas configuradas**: é com elas que a API se recupera sozinha quando o `JWT_SECRET` muda (→ [[cmp-importar-google]]).

### var-outras
`tipo: variavel · varia: sim`

**Railway, serviço captura:**

| Variável | Valor |
|---|---|
| `DATABASE_URL` | conexão direta, `sslmode=require` |
| `CRON_SECRET` | 32 bytes ou mais |
| `SPREADSHEET_MODE` | `google` (ou `local` com `SHEET_PATH`) |
| `CORS_ALLOWED_ORIGINS` | URL da Vercel |
| `TRUSTED_PROXIES` | faixas do proxy |
| `API_HOST` | `0.0.0.0` |
| `PORT` | definida pelo Railway |
| `DEV_MODE` | `false` |
| `RATE_LIMIT_PER_MINUTE` | `600` |
| `WORKER_POLL_INTERVAL` | `2s` |
| `WORKER_BATCH` | `10` |

**Railway, serviço qr-service:**
- `RAILWAY_DOCKERFILE_PATH=qr-service/Dockerfile` (o root é a raiz do repo, porque a imagem precisa de `contracts/`);
- `QR_RATE_LIMIT_PER_MINUTE=120`;
- `QR_DOWNLOAD_TIMEOUT_SECONDS`.

**Vercel:**

| Variável | Valor |
|---|---|
| `NEXT_PUBLIC_STORE_NAME` | **[VARIA]** nome da loja |
| `NEXT_PUBLIC_UPLOAD_PROVIDER` | `upstash` (vazio também vale em produção) |
| `NEXT_PUBLIC_API_BASE_URL` / `NEXT_PUBLIC_QR_BASE_URL` | vazias (mesma origem) |
| `API_PROXY_TARGET` / `QR_PROXY_TARGET` | URLs do Railway |
| `JWT_SECRET` | o mesmo dos outros serviços |
| `UPSTASH_BLOB_TOKEN` | token do bucket |

Somente desenvolvimento: `PHOTO_PUBLIC_BASE_URL`, `LOCAL_UPLOAD_BASE_URL` e `LOCAL_UPLOAD_DIR`.

---

## 6. Falhas: sintoma → causa → correção

### fal-jwt-trocado
`tipo: falha · severidade: alta · visto_em: 2026-12-31 · varia: nao`

- **Sintoma:** o QR sai, mas a captura fica em "Indo p/ planilha" para sempre.
- **Log:** `planilha_indisponivel ... "nao foi possivel decifrar a configuracao do Google Sheets (JWT_SECRET mudou?)"` e `worker_passo ... adiados=N`.
- **Causa:** [[var-jwt-secret]] foi trocado depois de salvar [[tbl-google-config]].
- **Correção automática** (desde o commit `5bd51ed`): com [[var-google]] no Railway, basta reiniciar ou fazer redeploy do serviço captura. Confirme no log `google_config_ilegivel` e depois `captura_na_planilha`.
- **Correção manual:** salve a config de novo em [[cmp-painel-google]].
- **Prevenção:** não troque o segredo sem manter `GOOGLE_*` no ambiente.

### fal-upload-503
`tipo: falha · severidade: alta · varia: nao`

- **Sintoma:** a fila mostra "Falha ao enviar a foto (HTTP 503): …".
- **Causa:** o SDK do Upstash usa 503 para várias falhas. Leia o detalhe que vem depois do `:`:

| Detalhe | Causa | Correção |
|---|---|---|
| "Envio de fotos indisponível" ou log da Vercel "Rota de upload indisponível" | falta [[var-upstash-token]] | criar a variável e fazer **Redeploy** |
| `could not reach the upload route` | rota fora do ar | ver o deploy da Vercel |
| "…almost always CORS" | o bucket não aceita PUT vindo do domínio | liberar o CORS no bucket |

### fal-sheets-acesso
`tipo: falha · severidade: alta · varia: nao`

- **Log:** `planilha_indisponivel ... abrindo o Google Sheets` com 403 / permission.
- **Causa:** a planilha não está compartilhada com o `client_email` da conta de serviço.
- **Correção:** compartilhar como **Editor**.

### fal-sheets-desligado
`tipo: falha · varia: nao`

- **Log:** `planilha_indisponivel ... Google Sheets nao esta configurado`.
- **Causa:** a config não existe ou foi desligada.
- **Correção:** configurar no painel ou em [[var-google]] e reiniciar.

### fal-fila-travada
`tipo: falha · corrigida_em: 9eda40f · varia: nao`

- **Sintoma (antigo):** a captura ficava presa em "Aguardando envio" com uma conexão pendurada.
- **Causa:** o `fetch` não tinha timeout.
- **Hoje:** [[cmp-http]] cancela em 60 s ou 120 s. Se o sintoma voltar, confira se o `buscar()` ainda é usado em todas as etapas.

### fal-foto-camera
`tipo: falha · corrigida_em: fdce098 · varia: nao`

- **Sintoma:** a foto da câmera falha no Safari ou Android ao ser reduzida.
- **Causa:** o navegador recusa `createImageBitmap` com `imageOrientation`.
- **Hoje:** há um plano B em [[cmp-captura-form]].

### fal-dead
`tipo: falha · varia: nao`

- **Sintoma:** histórico em `FAILED`. Log `captura_dead`.
- **Causa:** 8 falhas da própria captura (não falhas da planilha).
- **Correção:** corrigir a causa (`last_error`) e chamar `POST /api/internal/dead-events/requeue` com `CRON_SECRET` (→ [[rb-dead]]).

### fal-rejected
`tipo: falha · varia: nao`

- **Sintoma:** item "Recusada" na fila do celular.
- **Causa:** erro de validação 400, listado em `erros[]` por campo.
- **Correção:** corrigir o dado e tocar em "Tentar de novo", ou descartar.

### fal-auth
`tipo: falha · varia: nao`

- **Sintoma:** "Precisa entrar de novo".
- **Causa:** o token expirou, ou o `JWT_SECRET` mudou.
- **Correção:** emitir um token novo ([[cmp-mint-token]]) e entrar de novo. A fila retoma sozinha.

### log-worker
`tipo: log · arquivo: cmd/worker/main.go, internal/drain/drain.go · varia: nao`

Dicionário dos logs do worker e da API:

| Log | Significado |
|---|---|
| `worker_no_ar` | o worker subiu |
| `api_no_ar` | a API subiu |
| `nada a aplicar: banco atualizado` | as migrations já estavam em dia |
| `google_config_do_banco` | as variáveis `GOOGLE_*` foram ignoradas (o banco manda) |
| `google_config_ilegivel` | a API está reimportando a config |
| `planilha_indisponivel` | o Google não abriu e o lote foi adiado em 30 s. Veja o `erro` |
| `captura_na_planilha` | uma linha foi gravada |
| `captura_falhou` | a captura falhou e a tentativa contou |
| `captura_dead` | a captura virou DEAD |
| `worker_passo processados/ja_existiam/falhas/mortos/adiados` | resumo da passada |
| `worker_passo_prazo` | a passada estourou os 3 min |
| `evento_com_lease_perdido` | outro worker assumiu o evento (nada é gravado) |
| `planilha_aviso linha_vazia_no_meio` | há um buraco manual na planilha |

---

## 7. Runbooks

### rb-captura-nao-chega
`tipo: runbook · varia: nao`

1. No histórico do app: se a captura nem existe, o problema é no celular (vá para o passo 5). Se aparece "Indo p/ planilha", o problema é no worker.
2. No Railway, serviço captura, Logs: procure `worker_no_ar`. Se não aparecer, o container está reiniciando sem parar: leia o erro antes do restart.
3. Procure `planilha_indisponivel` e leia o `erro`. Vá para [[fal-jwt-trocado]], [[fal-sheets-acesso]] ou [[fal-sheets-desligado]].
4. Procure `captura_falhou` / `captura_dead` e leia a `causa`.
5. No celular, na fila: a mensagem "Última falha" indica a etapa (`enviar a foto`, `gerar o QR Code`, `salvar a captura`) e o HTTP. Vá para [[fal-upload-503]] e [[fal-auth]].

### rb-trocar-jwt
`tipo: runbook · varia: nao`

1. Gere um segredo com 32 bytes ou mais.
2. Troque nos 3 lugares: Railway captura, Railway qr-service e Vercel.
3. Garanta que [[var-google]] está no Railway.
4. Faça o redeploy dos três.
5. Confira `google_config_ilegivel` e depois `captura_na_planilha`.
6. Emita tokens novos para todos ([[cmp-mint-token]]). Os antigos deixam de valer.

### rb-dead
`tipo: runbook · varia: nao`

1. Liste: `GET /api/internal/dead-events` com o `CRON_SECRET`.
2. Corrija a causa.
3. Reenfileire: `POST /api/internal/dead-events/requeue`.

O reenvio é seguro, porque a foto 1 na coluna H impede linha duplicada.

### rb-reconstruir-planilha
`tipo: runbook · status: manual (sem comando dedicado ainda) · varia: nao`

A planilha é um dado derivado: [[tbl-capturas]]`.payload` tem tudo. Não existe ainda um comando que reconstrói uma planilha nova.

Caminho manual:
1. Crie uma planilha nova a partir do modelo (`go run ./cmd/gerar-planilha`).
2. Aponte a config para ela.
3. Volte os eventos para `PENDING` com SQL controlado, **com backup antes**.

O worker regrava tudo, sem duplicar, pela foto 1.

### rb-testes
`tipo: runbook · varia: nao`

| O que testar | Comando |
|---|---|
| tudo | `.\scripts\test-all.ps1` (Go com `-race` + pytest + vitest, cobertura ≥ 80%) |
| Postgres de teste local | `.\scripts\test-db.ps1 start`, depois `$env:TEST_DATABASE_URL='postgres://postgres@localhost:55432/postgres?sslmode=disable'` |
| web | `cd web; npx tsc --noEmit; npx vitest run` |

Sem a variável `TEST_DATABASE_URL`, os testes que precisam de banco são **pulados**, não reprovados.

### rb-deploy
`tipo: runbook · varia: nao`

Um push no `master` faz o deploy na Vercel e no Railway. As migrations rodam no start do container.

**Toda mudança precisa conviver com a versão anterior durante o deploy** (→ [[inv-rolling]]).

Depois do deploy, confira `GET /health` nos dois serviços do Railway.

---

## 8. Invariantes e checklist para outro cliente

### inv-fonte-verdade
`tipo: invariante · varia: nao`

Postgres + Blob são a fonte da verdade. A planilha é derivada e pode ser reconstruída. **Nunca** grave na planilha a partir do celular ou da API sem passar pelo outbox.

### inv-idempotencia
`tipo: invariante · varia: nao`

A idempotência funciona em três pontos:
- o `request_id` nasce no celular e vai até o fim;
- `UNIQUE` no banco, e 409 = sucesso;
- no destino, o worker procura a foto 1 na coluna H antes de inserir.

O resultado é efeito *effectively-once* (aplicado uma vez só) em toda a cadeia.

### inv-append-only
`tipo: invariante · varia: nao`

Planilha: só linhas novas, RAW, sem preencher buracos. Blob: chave nova por envio. `audit_log`: só inserção.

### inv-falha-isolada
`tipo: invariante · varia: nao`

Se o Google ou o Blob cair, a captura **não para**. A fila do celular e o outbox absorvem. Falha do destino adia sem gastar tentativa. Falha da própria captura gasta tentativa e vai até DEAD na 8ª.

### inv-rolling
`tipo: invariante · varia: nao`

O contrato da captura **recusa chaves desconhecidas no JSON**. Por isso:
- dado novo vindo do celular vai em **cabeçalho opcional** (exemplo: `X-Captured-At`) ou só entra depois que a API nova estiver no ar;
- coluna nova no banco entra **nula**.

### inv-contrato
`tipo: invariante · arquivo: contracts/categorias.json · varia: sim [VARIA: categorias/abas]`

Uma fonte só do contrato, lida por Go, TypeScript e Python. Ela define as categorias, as abas, os serviços de OS, os estados, `prefixo_blob=/captures/` e os limites (nome com 2 a 120 caracteres, 1 a 3 fotos, URL com até 512 e centavos até 10.000.000).

Neste projeto há 7 categorias, 6 de PRODUTO e 1 de OS: `fones`, `carregadores_fontes`, `carregadores_wireless`, `capas_protecao`, `adaptadores`, `acessorios_gerais` e `assistencia_tecnica`.

Para mudar: edite o JSON e rode os testes de contrato das 3 linguagens.

### chk-novo-cliente
`tipo: runbook · varia: sim`

Checklist para hospedar ou manter outro cliente da família:
1. **Neon:** projeto novo, conexão direta, usuário com privilégio mínimo, restauração no tempo (PITR).
2. **Upstash:** bucket **público** novo. Token só na Vercel. Host em `ALLOWED_BLOB_HOSTS`.
3. **Google:** planilha nova a partir de `cmd/gerar-planilha`, conta de serviço com acesso de **Editor**, e `GOOGLE_*` no Railway.
4. **Railway:** serviços `captura` e `qr-service`, cada um com domínio público. Mesmo `JWT_SECRET`, `DEV_MODE=false` e `CORS_ALLOWED_ORIGINS` com a URL da Vercel.
5. **Vercel:** `NEXT_PUBLIC_STORE_NAME`, os proxies, `JWT_SECRET` e `UPSTASH_BLOB_TOKEN`.
6. **Contrato:** ajuste [[inv-contrato]] se as categorias mudarem.
7. **Acesso:** emita tokens com [[cmp-mint-token]].
8. **Teste ponta a ponta:** uma captura deve aparecer na planilha em menos de 10 s. Com o celular offline, a captura entra na fila, sincroniza ao voltar a rede e mantém a hora real.
9. **Segredos:** guarde num cofre por cliente. **Nunca** em arquivo do repositório nem em `NEXT_PUBLIC_*`.

---

## 9. Arestas (triplas)

| origem | relação | destino |
|---|---|---|
| svc-web | contém | cmp-fila-pwa |
| svc-web | contém | cmp-captura-form |
| svc-web | contém | cmp-upload-route |
| svc-web | contém | cmp-painel-google |
| svc-web | repassa_para | svc-api |
| svc-web | repassa_para | svc-qr |
| cmp-fila-pwa | usa | cmp-http |
| cmp-fila-pwa | envia_foto_via | cmp-upload-route |
| cmp-fila-pwa | gera_etiqueta_em | svc-qr |
| cmp-fila-pwa | posta_captura_em | svc-api |
| cmp-upload-route | grava_em | sto-blob |
| cmp-upload-route | depende_de | var-upstash-token |
| cmp-upload-route | depende_de | var-jwt-secret |
| svc-qr | depende_de | var-jwt-secret |
| svc-qr | depende_de | var-allowed-blob-hosts |
| svc-api | grava_em | tbl-capturas |
| svc-api | grava_em | tbl-outbox |
| svc-api | executa | cmp-importar-google |
| svc-api | depende_de | var-jwt-secret |
| cmp-importar-google | lê | var-google |
| cmp-importar-google | grava_em | tbl-google-config |
| cmp-painel-google | grava_em | tbl-google-config |
| tbl-google-config | cifrada_com | var-jwt-secret |
| svc-worker | lê | tbl-outbox |
| svc-worker | usa | tbl-write-leases |
| svc-worker | usa | cmp-resolvedor |
| svc-worker | grava_em | sto-sheets |
| svc-worker | grava_em | tbl-audit |
| cmp-resolvedor | lê | tbl-google-config |
| cmp-entrypoint | inicia | svc-api |
| cmp-entrypoint | inicia | svc-worker |
| tbl-capturas | armazenada_em | sto-postgres |
| tbl-outbox | armazenada_em | sto-postgres |
| sto-sheets | derivado_de | tbl-capturas |
| fal-jwt-trocado | causada_por | var-jwt-secret |
| fal-jwt-trocado | corrigida_por | cmp-importar-google |
| fal-jwt-trocado | corrigida_por | cmp-painel-google |
| fal-upload-503 | causada_por | var-upstash-token |
| fal-sheets-acesso | afeta | sto-sheets |
| fal-dead | resolvida_por | rb-dead |
| fal-auth | resolvida_por | cmp-mint-token |
| rb-captura-nao-chega | consulta | log-worker |
| rb-trocar-jwt | previne | fal-jwt-trocado |
| inv-rolling | restringe | cmp-fila-pwa |
| inv-idempotencia | garantida_por | tbl-capturas |
| inv-idempotencia | garantida_por | svc-worker |
| inv-contrato | lido_por | svc-api |
| inv-contrato | lido_por | svc-web |
| inv-contrato | lido_por | svc-qr |
| chk-novo-cliente | configura | var-outras |

---

## 10. Histórico de decisões (2026-12-31)

| commit | decisão |
|---|---|
| `fdce098` | plano B para decodificar a foto da câmera (Safari/Android) |
| `9eda40f` | timeout em toda requisição da fila; a última falha aparece também em PENDING |
| `f978ed0` | QR em paralelo com as outras fotos; "Sincronizar agora" ignora a espera; "Enviando…" |
| `5296513` | worker e API esperam as goroutines antes de sair; prazo de 3 min por passada |
| `df9f420` | uma leitura de aba por lote no worker |
| `5bd51ed` | config do Google se recupera sozinha quando o `JWT_SECRET` muda |
| `f4e4c65` | hora real da captura (`X-Captured-At` → `captured_at`) na planilha |

**Ideias avaliadas e não adotadas:**
- **Escrita paralela na planilha:** a próxima linha livre precisa ser decidida em série.
- **CDC/Kafka/Avro:** há um consumidor só, e o outbox basta.
- **Fencing token no Google:** o destino não valida tokens. A idempotência pela foto 1 e a conferência da linha cobrem esse caso.
- **pprof exposto:** abriria uma superfície de ataque.
- **Gravar várias linhas numa só chamada:** se falhar no meio, não dá para saber o que entrou.
