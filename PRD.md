# PRD — AIP-CASCADE-CELL (Captura de balcão para loja de celular)

**Versão:** 0.6 (Fases 1–5 concluídas; imagens Docker prontas; plano de deploy em `PLANO-DE-DEPLOY.md`)
**Atualizado em:** 29/12/2026
**Referência de arquitetura:** `../AIP-CASCADE/AIP-CASCADE/PRD.md` (outbox transacional, idempotência dupla, auditoria append-only).
**Módulo Go:** `aipcell/captura`.

## 1. Produto
PWA offline-first para uma **PME de bairro de assistência técnica básica de smartphones e venda de acessórios**.
O atendente (celular, no balcão) ou o caixa (navegador, desktop) fotografa o item ou o aparelho, preenche os dados,
e o sistema gera um **QR Code (Pillow)** ligado à **1ª foto** e ao código do item/OS. A captura nunca se perde
(fila IndexedDB + outbox) e nunca duplica (`request_id` no Postgres + URL da 1ª foto na coluna H da planilha).

**Escopo:** o foco é o **cadastro de produtos** (abas 1–6). A assistência técnica entra como apoio, **isolada na aba 7**
(colunas próprias de OS): nenhum dado de serviço vai para as abas de produto, e o papel `tecnico` só enxerga essa aba.

## 2. Categorias (abas canônicas)
Fonte única: [`contracts/categorias.json`](contracts/categorias.json). Go, Python e TypeScript leem esse arquivo.

| # | Slug | Aba no Google Sheets | Tipo |
|---|---|---|---|
| 1 | `fones` | Fones de Ouvido | PRODUTO |
| 2 | `carregadores_fontes` | Carregadores & Fontes | PRODUTO |
| 3 | `carregadores_wireless` | Carregadores Wireless | PRODUTO |
| 4 | `capas_protecao` | Capas & Proteção | PRODUTO |
| 5 | `adaptadores` | Adaptadores & Conectividade | PRODUTO |
| 6 | `acessorios_gerais` | Acessórios Gerais | PRODUTO |
| 7 | `assistencia_tecnica` | Assistência Técnica (OS Básica) | OS |

Serviços de OS: `TROCA_TELA`, `TROCA_BATERIA`, `CONECTOR_CARGA`, `LIMPEZA_DESOXIDACAO`, `ORCAMENTO`.

## 3. Monorepo
```text
contracts/          categorias.json + fixtures/ (casos aceitos e recusados, usados pelas 3 linguagens)
migrations/         001–006 (embutidas no binário via embed.go)
cmd/migrate         aplica as migrations              (Fase 1)
cmd/api            API HTTP                          (Fase 3)
cmd/worker         drena o outbox para a planilha    (Fase 3)
cmd/mint-token     emite JWT operador/tecnico/admin  (Fase 3)
cmd/gerar-planilha gera a planilha modelo (7 abas)   (Fase 4)
internal/app       config e montagem comuns de api/worker
internal/gateway   rotas, JWT, CORS, rate limit, problem+json, upload dev
internal/repository capturas, outbox, auditoria, leases (SQL)
internal/drain     drenador + resolvedor da planilha (local/google)
internal/sheets    layouts, ProximaLinha (nextRow único), Google RAW, .xlsx local
internal/configplanilha credencial do Google cifrada (AES-GCM)
internal/storage   presign/upload de desenvolvimento
internal/domain     contrato Go da captura            (Fase 1)
internal/database   migrador                          (Fase 1)
qr-service/         FastAPI + Pillow: contrato.py (Fase 1), POST /qr/generate (Fase 2)
web/                Next.js PWA: src/lib (fila IndexedDB, sync, upload, QR), src/components (UI), /api/upload (Fase 4)
scripts/            setup.ps1, test-db.ps1, test-all.ps1, e2e.ps1, dev-qr.ps1, dev-api.ps1, dev-worker.ps1, dev-web.ps1, gerar-planilha.ps1
web/e2e/            Playwright (stack real, celular e desktop)              (Fase 5)
Dockerfile          imagem do serviço captura: migrate → api + worker       (deploy)
docker-entrypoint.sh
qr-service/Dockerfile imagem do qr-service (contexto = raiz do repo)        (deploy)
.dockerignore
planilha-aipcell.xlsx planilha modelo (7 abas + LEIA-ME), gerada por cmd/gerar-planilha
PLANO-DE-DEPLOY.md  passo a passo Vercel + Railway + Neon + Upstash + Google Sheets
```

## 4. Contrato da captura
Um payload para produto e OS. `tipo` precisa bater com a categoria (só `assistencia_tecnica` é `OS`).

| Campo | Regra |
|---|---|
| `request_id` | UUID; normalizado para minúsculas; `UNIQUE` no banco |
| `categoria`, `tipo` | slug do catálogo; tipo coerente |
| `subcategoria` | opcional; precisa estar na lista da categoria; proibida em OS |
| `sku` | 1–40; letras, números e `espaço ( ) . / : _ # + -`; começa com letra/número |
| `nome` | 2–120; sem caracteres de controle |
| `modelo`, `locacao`, `os.aparelho_modelo` | "rótulo": começa com letra/número; aceita acentos e `espaço ( ) [ ] . / : _ # + , & ' " - °`, mais o que o teclado do celular coloca sozinho: `– — ‘ ’ “ ” º ª` — ex.: `Prateleira A2 (Fones)`, `iPhone 13 / Tela`, `Prateleira B1 (Fontes) – gaveta 2` |
| `preco_centavos` | inteiro 0–10.000.000 (sem float; `39.9`, `"3990"` e `1e3` são recusados). **Obrigatório em produto, opcional em OS** (valor do serviço) |
| `quantidade`, `estado` | obrigatórios em produto, proibidos em OS; estado `NOVO`/`SEMINOVO`/`USADO` |
| `fotos` | 1–3 URLs https em `ALLOWED_BLOB_HOSTS` (exato ou `*.dominio`), dentro de `/captures/` (`prefixo_blob` do contrato); sem query, fragmento, userinfo, porta, `\`, espaços, escape `%` inválido, segmento vazio, `.` ou `..` (nem `%2e`); sem repetição. Mesma regra do AIP-CASCADE |
| `qr_code_url` | opcional; mesma regra das fotos |
| `target_url` | opcional; https, qualquer host |
| `os` | obrigatório em OS, proibido em produto: `servico`, `defeito` (3–500, aceita quebra de linha), `aparelho_modelo`, `cliente_nome`, `cliente_telefone` (BR com DDD, `+55` opcional → só dígitos), `orcamento_centavos?`, `prazo?` (`AAAA-MM-DD`) |

Normalização comum: NFC, sequências de espaço viram um espaço, opcionais vazios = ausentes.
Chaves desconhecidas são recusadas (inclusive variação de maiúsculas, como `NOME`).
Erros apontam o caminho: `fotos.0`, `os.prazo`.

**Por que as regras de URL são escritas à mão:** os parsers de URL do Go, do Python e do JS discordam em casos de borda
(porta vazia, escape `%` inválido, `https:host` sem barras). Cada regra explícita tem um caso em `contracts/fixtures`.

**Limitação conhecida:** depois do `JSON.parse`, o TS não distingue `1e3` de `1000`. O servidor (Go) é a autoridade.

## 5. Banco (PostgreSQL)
| Migration | Destaques |
|---|---|
| `001_create_capturas` | `request_id UNIQUE`, `categoria`/`tipo` com CHECK de coerência, `foto_principal_url`, `qr_code_url`, `status` |
| `002_create_outbox_events` | `PENDING\|PROCESSING\|PROCESSED\|DEAD`, `retry_count`, `next_retry_at`, `lease_until` só em PROCESSING, um evento por captura e tipo, índice parcial de claim |
| `003_create_audit_log` | trigger bloqueia UPDATE/DELETE/TRUNCATE; `payload_hash` SHA-256; `UNIQUE (request_id, action)` |
| `004_create_sheet_tabs` | as 7 abas semeadas nos modos `google` e `local` (o teste compara com o catálogo) |
| `005_create_google_sheet_config` | linha única; habilitado ⇔ `ciphertext` + planilha + versão de chave |
| `006_create_sheet_write_leases` | um lease de escrita por modo (`google`, `local`): só um worker escreve na planilha por vez |

**Regra de pooler:** nada usa advisory/session lock (nem o migrador, nem o worker). O migrador usa `LOCK TABLE ... IN EXCLUSIVE MODE` dentro da
transação e o protocolo simples (sem prepared statements no servidor), então funciona atrás de pooler em modo transaction.
O checksum ignora CRLF/LF (checkout no Windows não quebra o banco).

## 6. Segurança (desde o dia 1)
1. Validação real de campos (sem falsa rejeição) — coberta pelos fixtures.
2. 401 → `AUTH_REQUIRED` e pausa; 409 → sucesso idempotente — a API já responde 401/409 no formato certo ✅; a fila do PWA na Fase 4.
3. SSRF/upload: allowlist de host e `/captures/` no contrato; o qr-service confere magic bytes JPEG/PNG e só baixa do storage permitido, sem seguir redirect ✅ (upload de foto na Fase 4).
4. CORS só HTTPS explícito; JWT com `operador`/`tecnico`/`admin` — no qr-service ✅ e na API Go ✅ (`cmd/mint-token`).
5. Idempotência dupla — `request_id UNIQUE` ✅ + o worker procura a URL da 1ª foto na coluna H antes de escrever ✅.
6. Exportação CSV/JSON sanitizada contra CSV injection, UTF-8 válido — Fase 4.
7. **LGPD:** nome e telefone do cliente da OS ficam no banco; na planilha o telefone sai mascarado (`(11) 9****-4321`) ✅; o histórico da API não devolve dados do cliente ✅.

## 7. qr-service (`POST /qr/generate`)
Segue o gateway Go do AIP-CASCADE: JWT HS256 (`sub` + `exp` obrigatórios, papel `operador`, `tecnico` ou `admin`),
erros em `application/problem+json` (`https://aipcell/captura/probs/...`), CORS de origens exatas e limite por usuário (token bucket).

**Corpo:** `multipart/form-data` (ou `x-www-form-urlencoded` quando a foto vem por URL), até 2 MiB de imagem.

| Campo | Regra |
|---|---|
| `imagem` **ou** `imagem_url` | um dos dois. Arquivo JPEG/PNG (magic bytes iguais ao tipo declarado) ou URL do storage com a mesma regra das `fotos` |
| `sku`, `nome`, `categoria`, `locacao` | mesmas regras do contrato da captura |
| `preco_centavos` | inteiro em centavos (`"39,90"` é recusado); opcional em OS: sem ele a etiqueta sai sem preço |
| `target_url` | o que o QR abre: a URL pública da 1ª foto ou a página do item/OS |
| `mode` | `label` (padrão) ou `qr_only`; também aceito na query (`?mode=`), sem divergir do form |
| `ecc` | `M` (padrão) ou `H` (aguenta etiqueta riscada) |
| `armazenar` | `true` grava o PNG e devolve `201 {qr_code_url, sha256, bytes}`; sem storage configurado → `503` |

**Processamento (Pillow):** limite de 50 MP contra bomba de descompressão, `ImageOps.exif_transpose`, RGB sobre branco,
miniatura proporcional (máx. 1024 px). QR com zona de silêncio de 4 módulos e módulos inteiros (sem reamostragem).
`label` é uma etiqueta 800×600: miniatura da 1ª foto, QR, nome (até 2 linhas), SKU, categoria, preço em reais e locação,
na fonte Geist embutida (`app/fontes`, licença OFL), porque a fonte padrão do Pillow não tem acentos.

**Respostas:** `200 image/png` (`Cache-Control: no-store`) · `400` campo inválido (`erros: [{campo, codigo}]`) · `401`/`403` ·
`413` acima de 2 MiB · `415` tipo errado · `429` limite · `502` storage falhou ou redirecionou · `503` sem storage.

**Storage do PNG:** como no AIP-CASCADE, em produção o PWA envia o PNG pelo mesmo `/api/upload` (Upstash Blob) das fotos.
`armazenar=true` grava em `QR_STORAGE_DIR` e devolve `QR_PUBLIC_BASE_URL/captures/<uuid>/qrcode.png` (modo local);
a subida recusa uma base que não passe na regra das fotos.

**Ambiente:** `JWT_SECRET` (≥ 32 bytes), `CORS_ALLOWED_ORIGINS`, `ALLOWED_BLOB_HOSTS`, `QR_STORAGE_DIR` + `QR_PUBLIC_BASE_URL`
(opcionais, juntos), `QR_RATE_LIMIT_PER_MINUTE` (120), `QR_DOWNLOAD_TIMEOUT_SECONDS` (5). Subir: `.\scripts\dev-qr.ps1`.

## 8. API Go, worker e planilhas (Fase 3)

### 8.1 Rotas (`cmd/api`)
| Rota | Quem | O que faz |
|---|---|---|
| `GET /health/live`, `GET /health` | todos | vivo / banco respondendo (503 se não) |
| `POST /api/v1/capturas` (alias `POST /captura`) | operador, admin (produto); operador, tecnico, admin (OS) | valida, grava `capturas` + `outbox_events` na **mesma transação**; 201 + `Location` |
| `GET /api/v1/capturas?categoria&limite&antes` | todos os papéis | histórico paginado por cursor, sem dados do cliente |
| `GET /api/v1/abas` | todos os papéis | as 7 abas com subcategorias, serviços de OS e estados |
| `POST /api/v1/presign` (alias `POST /presign`) | todos os papéis | autoriza upload (corpo ≤ 8 KiB; dev) |
| `GET/PUT/DELETE /api/v1/google-spreadsheet-config` | admin | lê / testa e grava cifrada / desliga a planilha do Google |
| `POST /api/v1/drain/kick` | admin | drena agora |
| `POST` ou `GET /api/internal/drain` | `Bearer CRON_SECRET` | drena (até 50 eventos, 25 s); serve pro Vercel Cron |
| `GET /api/internal/dead-events` | `Bearer CRON_SECRET` | eventos DEAD e o último erro |
| `POST /api/internal/dead-events/requeue` | `Bearer CRON_SECRET` | devolve os DEAD para a fila depois de corrigir a causa |
| `GET /api/v1/dev/token?papel=`, upload local | só `DEV_MODE=true` e loopback | desenvolvimento |

**Respostas de erro** em `application/problem+json`. 400 traz `erros: [{campo, codigo}]` (mesmos códigos dos fixtures),
401 token ausente/inválido, 403 papel, 409 duplicado (traz `captura` com o id e o status originais), 413 corpo grande
(16 KiB), 415 Content-Type, 429 com `Retry-After`. `X-Idempotency-Key`, se vier, tem que ser igual ao `request_id`.

### 8.2 Worker (`cmd/worker`)
- Reivindica com `FOR UPDATE SKIP LOCKED` + `lease_until` (5 min); o valor do lease é o token de quem pode concluir.
- Antes de escrever pega o **lease de escrita** do modo (tabela 006) e o renova a cada evento: dois workers nunca
  disputam a mesma linha.
- Procura a URL da 1ª foto na coluna H: se já está lá, marca PROCESSED sem escrever (idempotência dupla).
- Escreve na `ProximaLinha` (única função, usada por Google e local), lê de volta e confere.
- Falha: backoff `min(300 s, 2^n) × (0,5–1,0)`; na 8ª vira **DEAD** e a captura FAILED. Erro permanente (payload
  ilegível, aba fora do catálogo) vai direto para DEAD. Lease expirado conta como tentativa (evento venenoso não trava).
- Planilha indisponível (Google fora, config desligada) ou lease de escrita ocupado: **adia sem gastar tentativa**.
- Acionamento: laço a cada `WORKER_POLL_INTERVAL` (2 s) + `NOTIFY drain_kick` quando a conexão permite `LISTEN`
  + `-once` + a rota de cron. Não depende de cron diário.
- Auditoria append-only com `payload_hash`, aba, linha e usuário.

### 8.3 Planilha
- Google: sempre `valueInputOption=RAW` (nunca interpreta fórmula), um intervalo contíguo por linha, retry em 429/5xx.
- Local: `.xlsx` em `SHEET_PATH`, gravado de forma atômica, células como texto.
- Na primeira passada cria as abas que faltam e o cabeçalho; **nunca sobrescreve** um cabeçalho diferente (erro para o admin).
- **Append-only de verdade:** a próxima linha é a seguinte à última usada. Buraco no meio gera aviso, nunca é preenchido.

| Layout | Colunas |
|---|---|
| Produto (abas 1–6) | A SKU · B NOME · C SUBCATEGORIA · D MODELO · E ESTADO · F QUANTIDADE · G PREÇO · **H FOTO 1** · I FOTO 2 · J FOTO 3 · K QR CODE · L LOCAÇÃO · M CAPTURADO EM · N REQUEST ID |
| OS (aba 7) | A Nº OS · B DESCRIÇÃO · C SERVIÇO · D APARELHO · E DEFEITO · F CLIENTE · G TELEFONE (mascarado) · **H FOTO 1** · I–N iguais · O PREÇO · P ORÇAMENTO · Q PRAZO |

Preço sai como `R$ 1.234,56`; data em `America/Sao_Paulo` (`dd/mm/aaaa hh:mm`).

### 8.4 Onde o CELL difere do AIP-CASCADE (e por quê)
| AIP-CASCADE | CELL | Motivo |
|---|---|---|
| `pkg/lock` (advisory lock de sessão) serializa o worker | `SKIP LOCKED` + lease por evento + lease de escrita em tabela | a especificação proíbe session lock atrás de pooler (porta 6543) |
| duplicado responde 200 | responde **409** com a captura original | pedido da especificação; o PWA trata 409 como sucesso |
| `FirstCleanRow` preenche buracos | `ProximaLinha` só acrescenta | append-only; não escreve no meio de dados de outra pessoa |
| foto até 1 MiB | até 2 MiB | mesmo limite do qr-service (câmera padrão de celular) |
| config do Google relida por `LISTEN` | relida a cada passada (compara `updated_at`) | `LISTEN` não funciona atrás de pooler em modo transaction |

### 8.5 Ambiente
Ver `.env.example`. Obrigatórios: `DATABASE_URL`, `JWT_SECRET` (≥ 32), `ALLOWED_BLOB_HOSTS`. `CORS_ALLOWED_ORIGINS`
sem `*`. `CRON_SECRET` (≥ 32) liga as rotas internas. `GOOGLE_SPREADSHEET_ID` + `GOOGLE_SA_JSON_B64` só importam na
primeira subida (o banco vira a fonte da verdade). Subir: `.\scripts\dev-api.ps1` e `.\scripts\dev-worker.ps1`.
Token: `$env:JWT_SECRET='...'; go run ./cmd/mint-token -sub <uuid> -role tecnico -days 30`.

## 9. PWA (Fase 4)

### 9.1 Fluxo
1. O atendente escolhe a aba (Alt+1..7 no desktop), fotografa (até 3 fotos; a 1ª vai na etiqueta) e preenche os campos.
2. **Salvar** grava a captura no IndexedDB **antes** de qualquer rede (`aipcell-captura`, store `fila`) e libera o formulário
   na hora; a locação fica preenchida para a próxima peça.
3. O sync (single-flight + Web Locks, roda ao salvar, ao voltar a internet, ao voltar para a aba e no vencimento do backoff):
   sobe as fotos → gera a etiqueta no `qr-service` a partir da **1ª foto** (QR aponta para a URL pública dela, ECC H) →
   sobe o `qrcode.png` → `POST /api/v1/capturas` com `X-Idempotency-Key`. Cada URL já enviada é salva no item: retry nunca
   reenvia foto nem QR.
4. A etiqueta pronta fica no preview (Imprimir / Baixar PNG) e num cache local de 30 etiquetas.

### 9.2 Estados da fila
| Estado | Quando | O que acontece |
|---|---|---|
| `PENDING` | novo ou falha transitória (rede, 408, 429, 5xx) | backoff `min(5 min, 1 s·2^(n-1))` com jitter 50–100% |
| `AUTH_REQUIRED` | 401 em qualquer etapa | **pausa toda a fila**, desloga e pede token; ao entrar de novo, retoma |
| `REJECTED` | 4xx de validação (400/413/415/422) | nunca reenvia sozinho; mostra os campos recusados; "Tentar de novo" ou "Descartar" |
| `RETRY_EXHAUSTED` | 8ª falha transitória | para; "Tentar de novo" zera as tentativas |
| (sai da fila) | 201 ou **409** (duplicado = sucesso idempotente) | etiqueta marcada "Na planilha" |

### 9.3 Telas
- **Celular (360–480 px):** abas roláveis numa linha, botão grande "Fotografar" (`capture="environment"`), alvos ≥ 44 px,
  barra inferior fixa (fila com contador · câmera · Salvar e gerar QR), fila offline logo abaixo do formulário.
- **Desktop (≥ 1024 px):** 7 abas em grade, 2 colunas (formulário | 1ª foto + etiqueta lado a lado, fixa no scroll),
  arrastar e soltar fotos, Ctrl+Enter salva, Alt+n troca a aba, histórico em tabela com filtro por categoria.
- Papel `tecnico` vê só a aba de OS; `admin` vê também o painel do Google Sheets.
- Fonte Geist (local, OFL), cores da marca `#0e7490` + âmbar para OS. Sem rolagem horizontal (medido a 393 e 1280 px).
- Exportar a fila em CSV (`;`, BOM UTF-8, CRLF, células iniciadas por `= + - @ \t \r | %` prefixadas com `'`) ou JSON.

### 9.3.1 OS
"Valor do serviço" é **opcional**: na recepção só existe o orçamento. A coluna O (PREÇO) da aba de OS fica vazia, a etiqueta sai sem preço e o histórico mostra "—". Nos produtos o preço continua obrigatório.

### 9.4 Upload
- Produção: `/api/upload` do próprio Next (Upstash Blob, igual ao AIP-CASCADE), autenticado pelo mesmo JWT, só JPEG/PNG,
  ≤ 2 MiB, caminho `captures/<uuid>/<nome>`.
- Desenvolvimento: `POST /api/v1/presign` da API Go (precisa de `PHOTO_PUBLIC_BASE_URL` https, ex.: túnel).
- Antes de enfileirar, a foto é reorientada (EXIF) e reduzida para ≤ 2048 px e ≤ 2 MiB no próprio aparelho.

### 9.5 Planilha modelo
`.\scripts\gerar-planilha.ps1` (ou `go run ./cmd/gerar-planilha -saida planilha-aipcell.xlsx`) cria a planilha com as
7 abas e os cabeçalhos da seção 8.3, gerados pelo **mesmo código do worker**, mais cabeçalho congelado, filtro, larguras,
colunas como texto e uma aba `LEIA-ME`. Serve como `SHEET_PATH` (modo local) ou para subir no Google Drive e abrir como
Planilhas Google (modo google). Não sobrescreve um arquivo existente sem `-Sobrescrever`.

### 9.6 Onde o CELL difere do AIP-CASCADE (e por quê)
| AIP-CASCADE | CELL | Motivo |
|---|---|---|
| Next 14 / zod 3 | Next 16 / zod 4 / vitest 4 | as versões antigas tinham vulnerabilidades no `npm audit` (hoje 0) |
| sem QR | etiqueta gerada pelo `qr-service` no sync, com a foto como arquivo | o QR precisa da URL pública da 1ª foto, que só existe depois do upload |
| — | cache das últimas 30 etiquetas no IndexedDB | reimprimir sem rede |

### 9.7 Ambiente do web
Ver `web/.env.example` (copie para `web/.env.local`). Subir: `.\scripts\dev-qr.ps1`, `.\scripts\dev-api.ps1`,
`.\scripts\dev-worker.ps1` e `.\scripts\dev-web.ps1` → http://localhost:3000.

### 9.8 Testes de ponta a ponta (Fase 5)
`.\scripts\e2e.ps1` sobe a stack **real**: banco `aipcell_e2e` recriado, binários Go, a planilha modelo como `SHEET_PATH`, qr-service (Pillow) e o build de produção do PWA em `.next-e2e`. Depois roda 14 testes em `mobile-chromium` (Pixel 5) e `desktop-chromium` (1280×800):
- produto: foto → etiqueta 800×600 → **QR lido** e apontando para a 1ª foto → linha certa na planilha;
- OS sem valor do serviço (técnico vê só a aba de OS), com o telefone mascarado;
- validação (campos vazios, GIF disfarçado de .jpg);
- offline → volta a rede → envia; 401 real da API → `AUTH_REQUIRED` → login → retoma;
- layout: sem rolagem horizontal, barra fixa, alvos ≥ 44 px no celular, 2 colunas, arrastar/soltar, Alt+n e Ctrl+Enter no desktop.

O que os testes acharam e foi corrigido:
- **travessão, aspas curvas e º/ª** (que o teclado do celular coloca sozinho) eram recusados: agora são aceitos nas três linguagens;
- o filtro da fila não tinha nome acessível;
- o histórico ficava espremido em meia tela no desktop de 1280 px.

## 10. Fases
| Fase | Escopo | Estado |
|---|---|---|
| 1 | Contratos e banco | ✅ |
| 2 | `qr-service` FastAPI + Pillow (`qr_only` e `label`) | ✅ |
| 3 | API Go, worker/outbox, mint-token, Sheets, `nextRow` único | ✅ |
| 4 | PWA Next.js responsiva, IndexedDB offline-first, planilha modelo | ✅ |
| 5 | Playwright `mobile-chromium` (Pixel 5) e `desktop-chromium` (1280×800) com a stack real (`scripts/e2e.ps1`) | ✅ |

## 11. Como rodar os testes
```powershell
.\scripts\setup.ps1      # uma vez: venv (uv, Python 3.13) e node_modules
.\scripts\test-all.ps1   # sobe o Postgres de teste e roda Go (-race), pytest e vitest (cobertura ≥ 80%)
.\scripts\e2e.ps1        # stack real + Playwright no celular (Pixel 5) e no desktop (1280×800)
.\scripts\test-db.ps1 stop
```
O Postgres de teste é descartável: fica em `.pgtest/` (fora do git), porta 55432, só em localhost.
O vitest usa no máximo 2 processos em paralelo (`maxWorkers: 2`): com mais, máquinas de 8 GB ficam sem memória.

Última rodada (29/12/2026): Go 13 pacotes ok · pytest 304 (99%) · vitest 252 (96,6%) · Playwright 14/14.

## 12. Deploy
Detalhes, variáveis e checklist de aceite: [`PLANO-DE-DEPLOY.md`](PLANO-DE-DEPLOY.md). Mesma topologia do AIP-CASCADE, mais o qr-service.

| Peça | Onde | Como |
|---|---|---|
| PWA + `/api/upload` | Vercel | Root `web`, com arquivos fora da raiz liberados (lê `../contracts`); rewrites para Railway |
| `captura` (api + worker) | Railway | `Dockerfile` da raiz; `docker-entrypoint.sh` roda `migrate` e depois api + worker |
| `qr-service` | Railway | `qr-service/Dockerfile` com contexto na raiz (`RAILWAY_DOCKERFILE_PATH`) |
| PostgreSQL | Neon | **conexão direta** (mantém `LISTEN`); o pooler também funciona (sem lock de sessão) |
| Fotos e QR | Upstash Blob | `UPSTASH_BLOB_TOKEN` só na Vercel; `ALLOWED_BLOB_HOSTS=*.blob.upstash.io` |
| Planilha | Google Sheets API | conta de serviço como editora da planilha modelo convertida; `SPREADSHEET_MODE=google` |

Imagens: multi-stage, usuário 10001, `HEALTHCHECK /health`, `DEV_MODE=false` em produção.
O worker roda sempre no container (laço de 2 s), então não depende de cron. `/api/internal/drain` com `CRON_SECRET` fica como reserva.

**Pendente antes de publicar:**
- construir as imagens (o Docker Desktop estava desligado; os binários Go para Linux compilam);
- teste de fumaça contra as URLs de produção;
- primeiro commit e repositório privado no GitHub.
