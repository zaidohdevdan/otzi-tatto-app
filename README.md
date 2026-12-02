# Ötzi Tattoo

Conversor profissional de decalque (stencil) para tatuadores, composto por uma API **Go 1.25 + PostgreSQL 16** (motor determinístico 1-bit + extração e remoção de fundo por IA sob demanda) e um **PWA em React 19 + Vite 8 (`web/`)** com mesa de luz digital, comparador Antes/Depois em GPU, simulador de carbono roxo, borracha vetorial e exportação em PNG.

---

## Principais Recursos

- **Estúdio Web PWA (`web/`)**:
  - **Captura sem fricção**: câmera traseira no celular, seleção de arquivo/galeria, drag & drop no desktop, colagem instantânea (`Ctrl+V` / `Cmd+V`) e 3 exemplos prontos do estúdio.
  - **Comparador Antes/Depois GPU** (`clip-path: inset`) com rótulos reativos ao foco do arraste (`Decalque` / `Original`).
  - **Simulador de Superfície em 0 ms**: alterne entre **Papel**, **Carbono Roxo** e **Dark** sem alterar o PNG exportado.
  - **Borracha vetorial em SVG** via Pointer Capture, atalhos de teclado e toasts via `sonner` + drawers via `vaul` com carregamento sob demanda (`React.lazy`).
  - **SAC & Verificação de Assinatura**: painel integrado (`SacDrawer`) com sincronização em `POST /api/v1/billing/sync` e suporte opcional via `VITE_SUPPORT_WHATSAPP_URL`.
- **Motor Determinístico de Estêncil (`internal/stencil`)**:
  - 6 estilos de refino disponíveis na prévia: Realismo P&B (`bw_realism`), Colorido (`color_realism`), Pontilhado (`stipple`), Lineart (`studio_line`), Blackwork (`blackwork`) e Dotwork (`dotwork`).
  - Controles de limiar tonal, rotação, recorte, espelhamento, espessura de traço, remoção de fundo, escala física em `cm` e cobertura estimada de tinta.
- **Extração & Remoção de Fundo com IA (`internal/ai`)**:
  - `POST /api/v1/stencil/{jobId}/extract-ai` e `POST /api/v1/stencil/{jobId}/remove-bg` via Google Gemini (edição generativa + fallback Vision) ou Alibaba Qwen Vision, com modo **HD 3×** exclusivo para o plano Pro.
  - Cache server-side e controle atômico de cota por usuário.
- **Planos SaaS (`internal/plan`, `internal/billing`)**:
  - **Demo (`Grátis`)**: prévia nos 6 estilos com marca d'água, export bloqueado, **2 créditos de IA (lifetime)**.
  - **Plus (`R$ 29,90/mês`)**: sem marca d'água, download/compartilhamento PNG, 6 estilos ilimitados, **60 créditos de IA/mês (máx. 8/dia)**.
  - **Pro (`R$ 59,90/mês`)**: tudo do Plus + **IA HD Pro (reconstrução 3×)**, **180 créditos de IA/mês (máx. 20/dia)**.

---

## Endpoints da API (`internal/http/handler.go`)

| Método | Rota | Finalidade |
| --- | --- | --- |
| `GET` | `/health` | Healthcheck da API, banco, status SMTP e uso global de IA |
| `POST` | `/api/v1/auth/register` | Cadastro de conta + emissão de sessão |
| `POST` | `/api/v1/auth/login` | Login + cookies `HttpOnly` / token |
| `POST` | `/api/v1/auth/forgot-password` | Solicita link de redefinição de senha via SMTP (anti-enumeração) |
| `POST` | `/api/v1/auth/reset-password` | Redefine senha via token único (30 min) e revoga sessões anteriores |
| `POST` | `/api/v1/auth/logout` | Encerra sessão e revoga token (`token_version`) |
| `GET` | `/api/v1/auth/me` | Valida e renova sessão autenticada atual |
| `DELETE` | `/api/v1/auth/me` | Exclusão permanente da conta e dados (LGPD) |
| `GET` | `/api/v1/plan` | Retorna plano e cotas atuais (visitante ou autenticado) |
| `POST` | `/api/v1/plan/subscribe` | Ativação/alteração de assinatura no modo `mock` |
| `POST` | `/api/v1/billing/checkout` | Gera link Checkout Pro (Pix + Cartão) no Mercado Pago |
| `POST` | `/api/v1/billing/sync` | Sincronização de assinatura com o provedor ativo |
| `POST` | `/api/v1/webhooks/mercadopago` | Webhook com assinatura HMAC-SHA256 do Mercado Pago |
| `POST` | `/api/v1/webhooks/revenuecat` | Webhook idempotente de eventos RevenueCat (Mobile) |
| `POST` | `/api/v1/stencil` | Upload (máx. 10 MB) e geração inicial do decalque |
| `POST` | `/api/v1/stencil/{jobId}/reprocess` | Reprocessamento com novos parâmetros sem reupload |
| `POST` | `/api/v1/stencil/{jobId}/extract-ai` | Extração de tatuagem na pele com IA |
| `POST` | `/api/v1/stencil/{jobId}/remove-bg` | Remoção de fundo com IA |

---

## Segurança e Privacidade

- **Sessões Web & CSRF**: autenticação baseada em cookies `HttpOnly; SameSite=Lax` (`__Host-otzi_session` sob HTTPS) com proteção CSRF Double-Submit (`otzi_csrf` + header `X-CSRF-Token`), sem gravação de tokens ou credenciais em `localStorage`/`sessionStorage`. Suporta também Bearer JWT para clientes de API.
- **Hashing & Revogação**: senhas com PBKDF2-HMAC-SHA256 e tokens JWT HS256 de curta duração (24h) com invalidação imediata por `token_version` no logout.
- **Cotas de IA autenticadas**: `extract-ai` e `remove-bg` exigem conta autenticada e aplicam reserva/estorno atômico de cota no PostgreSQL (`internal/db/migrations/004_ai_quota_periods.sql`).
- **Limites de imagem & CSP**: validação prévia de dimensões antes da decodificação completa (até **8192 px** por eixo e **36 MP**, máx. 10 MB) e CSP estrita no `web/index.html`.
- **Trava de Produção (`cmd/api/main.go`)**: quando `OTZI_ENV=production`, a API exige `OTZI_JWT_SECRET` (>= 32 bytes), `ALLOWED_ORIGINS`, `DATABASE_URL` com TLS (rejeita `sslmode=disable`) e billing ativo (`OTZI_BILLING_MODE=mercadopago` + `OTZI_MP_ACCESS_TOKEN` + `OTZI_MP_WEBHOOK_SECRET`, ou RevenueCat).
- **Conformidade LGPD & Recuperação de Senha**: Política de Privacidade e Termos de Uso integrados (`/privacidade`, `/termos` e rodapé/Auth/Paywall/SAC), exclusão de conta em 1 gesto (`DELETE /api/v1/auth/me`) e fluxo de redefinição via SMTP (`internal/mail`) com token de uso único (30 min) e hash SHA-256 no banco (`005_password_resets.sql`).

---

## Estrutura do Repositório

```text
otzi-tatto-app/
├── cmd/api/                 # Entrypoint HTTP, wiring e validação de produção
├── internal/
│   ├── ai/                  # Extração e remoção de fundo (Gemini / Qwen)
│   ├── auth/                # Cadastro, login, PBKDF2, JWT 24h e token_version
│   ├── billing/             # Mercado Pago Checkout Pro + RevenueCat
│   ├── db/                  # Pool pgx/v5 e migrations SQL (001 a 005)
│   ├── http/                # Rotas REST, rate limiting, CORS, CSRF, guard IA e cookies
│   ├── mail/                # Envio transacional SMTP (TLS/STARTTLS + MIME)
│   ├── plan/                # Catálogo Demo/Plus/Pro e cotas diárias/mensais
│   ├── stencil/             # Pipeline 1-bit, modos de refino e métricas
│   └── store/               # JobStore em memória (TTL=30m, cap=200) e cache IA
├── deploy/                  # Caddy, Postgres TLS e scripts de backup/healthcheck
├── web/                     # React 19 + Vite 8 + Tailwind v4 PWA
│   ├── index.html           # Meta tags PWA + CSP
│   ├── vite.config.ts       # Config VitePWA (Workbox) + proxy /api para :8080
│   └── src/                 # App, features/{capture,studio,auth,paywall,sac,legal}, lib/
├── mobile/                  # App React Native + Expo legado (mantido com CI)
├── Dockerfile               # Build multi-stage Go estático (Alpine 3.21, non-root)
├── docker-compose.yml       # Stack local PostgreSQL 16 (porta 5433) + API (:8080)
└── .github/workflows/ci.yml # CI: Backend (Go + Postgres + Docker), Web PWA e Mobile
```

---

## Desenvolvimento Local

### 1. Backend + PostgreSQL (Docker Compose)

```bash
cp .env.example .env
docker compose up -d --build
curl http://127.0.0.1:8080/health
```

> Em desenvolvimento, você pode rodar apenas o Postgres (`docker compose up -d postgres`) e subir a API via `go run ./cmd/api`, ou usar a stack completa em container na porta `8080`.

### 2. Frontend Web PWA (`web/`)

```bash
cd web
npm install
npm run dev
```

O servidor Vite sobe em `http://127.0.0.1:5173` com proxy automático de `/api` e `/health` para `http://127.0.0.1:8080`.

### 3. App Mobile Expo Legado (`mobile/`)

```bash
cd mobile
npm install
npx expo start
```

---

## Deploy em Produção (VPS + Docker Compose + Caddy)

A stack de produção definida em [docker-compose.prod.yml](file:///home/zaidoh/dsw/otzi-tatto-app/docker-compose.prod.yml) sobe **PostgreSQL 16 com TLS**, **API Go (`OTZI_ENV=production`)** e **Caddy 2** servindo `web/dist` + proxy reverso `/api/*` e `/health` sob o mesmo domínio HTTPS com certificado automático:

1. Aponte o registro DNS (`A`/`AAAA`) do seu domínio para o IP público da VPS e libere as portas `80/tcp`, `443/tcp` e `443/udp`.
2. Crie e configure o `.env.prod` no servidor (gere `OTZI_JWT_SECRET` com `openssl rand -hex 32`):
   ```bash
   cp .env.prod.example .env.prod
   chmod 600 .env.prod
   ```
3. Suba a stack de produção:
   ```bash
   docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
   ```
4. Verifique a saúde e os logs:
   ```bash
   docker compose -f docker-compose.prod.yml ps
   curl -fsS https://SEU_DOMINIO/health
   ```
5. Agende backups diários do PostgreSQL e monitoramento `/health` na VPS (`crontab -e`):
   ```cron
   15 3 * * * cd /opt/otzi-tatto-app && ./deploy/backup/backup-postgres.sh >> /var/log/otzi-backup.log 2>&1
   */5 * * * * cd /opt/otzi-tatto-app && ./deploy/backup/healthcheck-alert.sh https://SEU_DOMINIO/health >> /var/log/otzi-health.log 2>&1
   ```
   *(Para restaurar manualmente: `./deploy/backup/restore-postgres.sh backups/postgres/arquivo.dump --yes`.)*

---

## Principais Variáveis de Ambiente

| Variável | Descrição | Padrão / Exemplo |
| --- | --- | --- |
| `OTZI_ENV` | Modo do servidor (`development` ou `production`) | `development` |
| `PORT` | Porta HTTP da API | `8080` |
| `DATABASE_URL` | String PostgreSQL (`sslmode=require` em produção) | `postgres://otzi:...@127.0.0.1:5433/otzi?sslmode=disable` |
| `OTZI_JWT_SECRET` | Segredo HS256 dos tokens (mín. 32 bytes em produção) | — |
| `ALLOWED_ORIGINS` | Origens permitidas no CORS separadas por vírgula | — |
| `OTZI_TRUSTED_PROXIES` | IPs/CIDRs de proxies reversos confiáveis | — |
| `OTZI_AI_PROVIDER` | Provedor IA (`auto`, `cloudflare`, `gemini`, `gemini_vision`, `qwen_vision`) | `auto` |
| `OTZI_GEMINI_API_KEY` | Chave da API Google Gemini | — |
| `OTZI_GEMINI_IMAGE_MODEL` | Modelo padrão de imagem Gemini | `gemini-2.5-flash-image` |
| `OTZI_GEMINI_VISION_MODEL` | Modelo Vision de fallback Gemini | `gemini-3.5-flash-lite` |
| `OTZI_GEMINI_PRO_IMAGE_MODEL` | Modelo de imagem IA HD Pro | `gemini-3-pro-image-preview` |
| `OTZI_DASHSCOPE_API_KEY` | Chave Alibaba DashScope / Qwen (opcional) | — |
| `OTZI_CLOUDFLARE_ACCOUNT_ID` | Account ID da Cloudflare para Workers AI | — |
| `OTZI_CLOUDFLARE_API_TOKEN` | API Token Cloudflare com permissão Workers AI | — |
| `OTZI_CLOUDFLARE_IMAGE_MODEL` | Modelo padrão de imagem Cloudflare | `@cf/black-forest-labs/flux-2-klein-4b` |
| `OTZI_CLOUDFLARE_PRO_IMAGE_MODEL` | Modelo HD Pro de imagem Cloudflare | `@cf/black-forest-labs/flux-2-klein-9b` |
| `OTZI_BILLING_MODE` | `mock` (dev), `mercadopago` (web) ou `revenuecat` | `mock` |
| `OTZI_PUBLIC_URL` | URL pública HTTPS usada como retorno/webhook no checkout | — |
| `OTZI_MP_ACCESS_TOKEN` | Access Token da aplicação Mercado Pago | — |
| `OTZI_MP_WEBHOOK_SECRET` | Assinatura secreta de Webhooks do Mercado Pago | — |
| `OTZI_MP_SANDBOX` | Usa `sandbox_init_point` para testes (`true`/`false`) | `false` |
| `OTZI_REVENUECAT_WEBHOOK_AUTH` | Token Bearer esperado no webhook RevenueCat (opcional) | — |
| `OTZI_REVENUECAT_API_KEY` | Chave API v1 do RevenueCat para sync (opcional) | — |
| `VITE_API_URL` | URL base da API no build do `web/` (vazio = mesmo domínio) | `""` |
| `VITE_SUPPORT_WHATSAPP_URL` | Link HTTPS de atendimento exibido no `SacDrawer` | — |
| `VITE_SUPPORT_EMAIL` | E-mail de suporte / DPO exibido na tela LGPD (`LegalDrawer`) | — |
| `OTZI_AI_GLOBAL_DAILY_CAP` | Teto global diário (UTC) de chamadas à IA (`0` = ilimitado) | `500` (prod) |
| `OTZI_SMTP_HOST` | Host do servidor SMTP para envio de recuperação de senha | — |
| `OTZI_SMTP_PORT` | Porta SMTP (`587` STARTTLS ou `465` TLS implícito) | `587` |
| `OTZI_SMTP_USER` | Usuário/login SMTP | — |
| `OTZI_SMTP_PASS` | Senha ou token SMTP | — |
| `OTZI_MAIL_FROM` | Remetente oficial dos e-mails transacionais | — |

---

## Testes e Qualidade (CI)

### Web PWA (`web/`)

```bash
cd web && npm run check
```

Executa em sequência: `eslint .`, `prettier --check`, `tsc --noEmit`, `vitest run` e `vite build` (gerando `dist/` e Service Worker PWA).

### Backend (`Go`)

```bash
go vet ./...
go test -count=1 ./internal/... ./cmd/...
```

*(Com PostgreSQL rodando em `127.0.0.1:5433`, exporte `OTZI_TEST_DATABASE_URL="postgres://otzi:otzi_dev_change_me@127.0.0.1:5433/otzi?sslmode=disable"` para incluir os testes de integração em `internal/db`.)*

### Mobile Legado (`mobile/`)

```bash
cd mobile && npm run check
```
