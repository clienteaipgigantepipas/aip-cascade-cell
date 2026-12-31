# Plano de deploy: AIP-CASCADE-CELL

**Stack:** Vercel (PWA) · Railway (API + worker, qr-service) · Neon (PostgreSQL) · Upstash Blob (fotos e QR) · Google Sheets API (planilha).
**Base:** mesma topologia do AIP-CASCADE (Vercel + Railway + Neon + Upstash). O CELL acrescenta o `qr-service`.

## 1. Topologia

```text
 celular / caixa ──https──> Vercel (Next.js PWA)
                              ├─ /api/upload ──────────> Upstash Blob (fotos + qrcode.png)
                              ├─ /api/v1/*  (rewrite) ─> Railway: captura  (cmd/api + cmd/worker)
                              └─ /qr/*      (rewrite) ─> Railway: qr-service (FastAPI + Pillow)
                                                          │
                              Neon: PostgreSQL <──────────┘ (capturas, outbox, auditoria)
                              worker ──Google Sheets API (RAW, append-only)──> planilha da loja
```

- O navegador só fala com a Vercel (mesma origem). O token nunca vai para outro domínio e não há CORS no navegador.
- O worker roda **continuamente** (laço de 2 s), então não depende do cron de 1×/dia da Vercel, que era o problema X3 do AIP-CASCADE. A rota `/api/internal/drain` com `CRON_SECRET` fica como acionador reserva.

| Serviço | Onde | Imagem/Build | Porta | Health |
|---|---|---|---|---|
| `captura` (api + worker) | Railway | `Dockerfile` da raiz (Go, multi-stage, igual ao AIP-CASCADE) | `$PORT` | `GET /health` |
| `qr-service` | Railway | `qr-service/Dockerfile`, contexto na raiz (Python 3.13 slim + Pillow) | `$PORT` | `GET /health` |
| `postgres` | Neon | — | 5432 (direta) | — |
| `web` | Vercel | `web/` (Next 16) | — | `/` |
| Blob | Upstash | — | — | — |

## 2. Antes do deploy (no repositório)

| # | Tarefa | Estado |
|---|---|---|
| 0.1 | `.\scripts\test-all.ps1` (**TUDO OK**) e `.\scripts\e2e.ps1` (**E2E OK**, 14/14 no celular e no desktop com a stack real). Rodar de novo antes de cada deploy. | ✅ |
| 0.2 | `Dockerfile` (raiz): Go multi-stage → alpine, usuário 10001, `HEALTHCHECK /health`; `docker-entrypoint.sh` roda **migrate → api + worker** e derruba o container se um dos dois cair (o Railway reinicia). | ✅ (não construído localmente: Docker Desktop desligado) |
| 0.3 | `qr-service/Dockerfile`: Python 3.13 slim, só as dependências de produção, Geist e `contracts/categorias.json` dentro da imagem, usuário 10001. **Contexto = raiz do repo.** | ✅ (idem) |
| 0.4 | `.dockerignore` na raiz (sem web, testes, .env, planilhas, .venv). | ✅ |
| 0.5 | API e qr-service escutam em `0.0.0.0:$PORT` no Railway (`API_HOST=0.0.0.0`). Conferir que o `cmd/api` aceita isso fora do modo dev. | conferir |
| 0.6 | Teste de fumaça `scripts/smoke.ps1` contra as URLs de produção: health dos serviços, token, presign desligado, upload de foto, `/qr/generate`, captura e linha na planilha. | a fazer |
| 0.7 | "Valor do serviço" da OS é **opcional** (só o orçamento na recepção). A coluna PREÇO da aba de OS fica vazia até fechar. | ✅ |
| 0.8 | Primeiro commit e repositório privado no GitHub (Vercel e Railway fazem deploy a partir dele). | precisa do seu OK |

## 3. Passo a passo

### 3.1 Upstash Blob
1. Criar o bucket e copiar o **`UPSTASH_BLOB_TOKEN`**. Ele fica só na Vercel, nunca em `NEXT_PUBLIC_*`.
2. Anotar o host público das URLs (ex.: `xxxx.blob.upstash.io`). Ele vai em `ALLOWED_BLOB_HOSTS` como `*.blob.upstash.io`.

### 3.2 Google Sheets API
1. No Google Cloud: criar um projeto, **ativar a Google Sheets API** e criar uma **conta de serviço** com uma chave JSON.
2. Subir `planilha-aipcell.xlsx` no Google Drive e **abrir como Planilhas Google** (Arquivo › Salvar como Planilhas Google).
3. **Compartilhar** a planilha com o e-mail da conta de serviço como **Editor**.
4. Copiar o **ID** da planilha (o trecho entre `/d/` e `/edit` na URL).
5. Gerar o base64 da chave: `[Convert]::ToBase64String([IO.File]::ReadAllBytes("chave.json"))`. **Apague a chave do disco depois.**

### 3.3 Neon (PostgreSQL)
1. Criar o projeto (região **São Paulo / `sa-east-1`**, se houver; senão a mais próxima do Railway) e o banco `aipcell`.
2. Copiar as **duas** strings de conexão:
   - **Direta** (host sem `-pooler`): use no `DATABASE_URL` do serviço `captura`. A API e o worker são processos longos com poucas conexões, e a conexão direta mantém o `LISTEN drain_kick`, que acorda o worker na hora.
   - **Pooler** (host com `-pooler`): **não é obrigatória**. O CELL já foi feito para funcionar atrás dela (sem lock de sessão, problema X14 do AIP-CASCADE): o worker só perde o `LISTEN` e passa a depender do laço de 2 s.
3. Sempre com `?sslmode=require`.
4. As migrations rodam sozinhas no start do container (`cmd/migrate`, passo 0.2) e **sempre pela conexão direta**.
5. Criar um **usuário de app com privilégio mínimo** (como no AIP-CASCADE). A auditoria é append-only pelo trigger, mas o usuário da aplicação não deve ser dono das tabelas.
6. **Atenção ao autosuspend do Neon:** o worker consulta o banco a cada 2 s, então a compute **nunca dorme** e as horas de compute contam o tempo todo. Opções:
   - aceitar sempre ligado (simples e rápido);
   - ou `WORKER_POLL_INTERVAL=30s` com o `LISTEN`. O `LISTEN` também mantém a conexão aberta, então na prática fica ligado.
   Confira o limite de horas do seu plano Neon.
7. Ativar o **histórico/branch de restauração** (point-in-time restore) conforme o plano.

### 3.4 Railway
1. Criar o projeto (sem plugin de Postgres: o banco é o Neon).
2. Serviço **`captura`** (raiz do repo, `Dockerfile`):

| Variável                                | Valor                                                              |
| --------------------------------------- | ------------------------------------------------------------------ |
| `DATABASE_URL`                          | string **direta** do Neon (`...neon.tech/aipcell?sslmode=require`) |
| `JWT_SECRET`                            | aleatório, ≥ 32 bytes (**o mesmo** no qr-service e na Vercel)      |
| `CRON_SECRET`                           | aleatório, ≥ 32 bytes                                              |
| `SPREADSHEET_MODE`                      | `google`                                                           |
| `GOOGLE_SPREADSHEET_ID`                 | ID do passo 3.2 (só na 1ª subida; depois o banco manda)            |
| `GOOGLE_SA_JSON_B64`                    | base64 do passo 3.2 (só na 1ª subida; fica cifrado no banco)       |
| `ALLOWED_BLOB_HOSTS`                    | `*.blob.upstash.io`                                                |
| `CORS_ALLOWED_ORIGINS`                  | `https://<seu-app>.vercel.app` (e o domínio próprio, se tiver)     |
| `TRUSTED_PROXIES`                       | faixa do proxy do Railway (conferir na doc do Railway)             |
| `API_HOST`                              | `0.0.0.0`                                                          |
| `DEV_MODE`                              | `false` (desliga o token de dev, o presign e o upload local)       |
| `RATE_LIMIT_PER_MINUTE`                 | `600`                                                              |
| `WORKER_POLL_INTERVAL` / `WORKER_BATCH` | `2s` / `10`                                                        |

3. Serviço **`qr-service`**: Root Directory = **raiz do repo**, variável `RAILWAY_DOCKERFILE_PATH=qr-service/Dockerfile` (a imagem precisa de `contracts/`). Variáveis: `JWT_SECRET` (o mesmo), `CORS_ALLOWED_ORIGINS` (o mesmo), `ALLOWED_BLOB_HOSTS=*.blob.upstash.io`, `QR_RATE_LIMIT_PER_MINUTE=120`.
4. Gerar um **domínio público** para cada serviço (`captura-xxx.up.railway.app`, `qr-xxx.up.railway.app`).
5. Conferir `https://captura-xxx.up.railway.app/health` e `https://qr-xxx.up.railway.app/health`.
6. Volume **não é necessário** no modo `google`. Só seria preciso no modo local (`/data`, como no AIP-CASCADE).

### 3.5 Vercel
1. Importar o repo com **Root Directory = `web`**. Framework: Next.js. Deixe ligado **"Include files outside the Root Directory"** (o PWA importa `../contracts/categorias.json`).
2. Variáveis:

| Variável                      | Valor                                                    |
| ----------------------------- | -------------------------------------------------------- |
| `API_PROXY_TARGET`            | `https://captura-xxx.up.railway.app`                     |
| `QR_PROXY_TARGET`             | `https://qr-xxx.up.railway.app`                          |
| `JWT_SECRET`                  | o mesmo do Railway (a rota `/api/upload` valida o token) |
| `UPSTASH_BLOB_TOKEN`          | do passo 3.1                                             |
| `NEXT_PUBLIC_STORE_NAME`      | nome da loja                                             |
| `NEXT_PUBLIC_UPLOAD_PROVIDER` | `upstash` (ou vazio: em produção já é upstash)           |

3. Deploy. Depois, voltar ao Railway e acertar `CORS_ALLOWED_ORIGINS` com a URL final da Vercel.
4. Opcional: domínio próprio. Somar o domínio ao CORS.

### 3.6 Tokens da equipe
Um token por pessoa, válido por 30 dias:

```powershell
$env:JWT_SECRET = "<o mesmo do Railway>"
go run ./cmd/mint-token -sub <uuid-da-pessoa> -role operador -days 30   # balcão / caixa
go run ./cmd/mint-token -sub <uuid-da-pessoa> -role tecnico  -days 30   # só OS
go run ./cmd/mint-token -sub <uuid-da-pessoa> -role admin    -days 30   # dono (painel do Google)
```

Guardar quem recebeu cada `sub` (é ele que aparece na auditoria). Para renovar, gere outro token: o app pede o novo quando o antigo vencer, e a fila fica pausada, sem perder nada.

## 4. Teste de aceite em produção (antes de liberar para a loja)

- [ ] Health OK nos 2 serviços do Railway, e `/api/v1/dev/token` responde 404 (`DEV_MODE=false`).
- [ ] **Celular real** (Android e iPhone, se houver): instalar o PWA, fotografar com a câmera traseira, salvar → etiqueta com QR aparece → o QR, lido pela câmera do celular, abre a foto.
- [ ] A linha aparece na **aba certa** da planilha Google, com FOTO 1 = URL do QR, preço em `R$` e o telefone da OS mascarado.
- [ ] **Modo avião**: salvar 2 capturas → voltar a rede → as duas entram na planilha, sem duplicar.
- [ ] **Token vencido/errado** → o app pede login, a fila pausa e, depois de entrar, envia.
- [ ] **Desktop (caixa)**: arrastar foto, Ctrl+Enter, imprimir a etiqueta na **impressora da loja** (conferir tamanho e legibilidade do QR impresso).
- [ ] Técnico vê só a aba de OS. Admin vê o painel do Google.
- [ ] `GET /api/internal/dead-events` com `CRON_SECRET` → lista vazia.

## 5. Operação

- **Falhas:** capturas com 8 falhas ficam `DEAD`. Ver em `GET /api/internal/dead-events` e reenfileirar com `POST /api/internal/dead-events/requeue` (ambos com `Bearer CRON_SECRET`) depois de corrigir a causa (ex.: planilha não compartilhada).
- **Planilha:** a loja pode filtrar e formatar, mas **não pode** renomear abas, mudar a linha 1, apagar linhas no meio, nem editar as colunas H e N (está na aba LEIA-ME).
- **Backup:** restauração point-in-time do Neon, e o histórico de versões da planilha no Google.
- **Segredos:** trocar o `JWT_SECRET` invalida todos os tokens (use isso se um celular for perdido). Trocar o `CRON_SECRET` exige atualizar quem chama o drain.
- **Custos/planos:** conferir os limites atuais de Railway, Neon (horas de compute, item 3.3.6), Upstash e Google Cloud. **Vercel: o plano Hobby é para uso não comercial**; uma loja provavelmente precisa do Pro. Confirme nos termos da Vercel.

## 6. Ordem

1. Seção 2 (testes verdes, Dockerfiles, smoke, decisão da OS, commit/GitHub)
2. Upstash
3. Google (conta de serviço + planilha)
4. Neon
5. Railway (`captura`, `qr-service`)
6. Vercel
7. CORS final
8. Tokens
9. Aceite (seção 4)
10. Liberar para a loja
