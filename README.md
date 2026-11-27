# Ötzi Tattoo

Conversor profissional de estêncil para tatuadores, composto por um backend **Go 1.25 + PostgreSQL 16** (motor determinístico 1-bit + extração híbrida por IA) e um **PWA em React (`web/`)** com mesa de luz interativa, comparador Antes/Depois em tempo real, simulador de carbono roxo, download PNG e compartilhamento nativo.

---

## Principais Recursos

- **Estúdio Web PWA (`web/`)**:
  - **Mesa de Luz Interativa**: arraste & solte, colagem instantânea (`Ctrl+V`) ou câmera/galeria.
  - **Comparador Antes/Depois GPU** (`clip-path: inset`) para validar a fidelidade dos traços sobre a foto na pele.
  - **Simulador de Superfície em 0 ms**: alterne entre **Papel Branco**, **Carbono Roxo Hectográfico** e **Darkroom** sem alterar o PNG exportado.
  - **Borracha milimétrica** via Pointer Capture (`1,0 mm .. 12,0 mm`), atalhos de teclado (`C`, `E`, `M`, `I`, `Ctrl+Z`), toasts via `sonner` e drawers nativos via `vaul`.
  - **SAC & Verificação de Pagamentos**: painel integrado pronto para reconciliação com Mercado Pago / Pix (`POST /api/v1/billing/sync`).
- **Motor Determinístico de Estêncil 1-Bit (`internal/stencil`)**:
  - Classificação automática do tipo de entrada (`paper`, `flash`, `photo`) e ajuste de nitidez em alta definição (**576 px** padrão).
  - 6 modos de refino (`studio_line`, `bw_realism`, `color_realism`, `stipple`, `blackwork`, `dotwork`), supersampling **HD 3×** para assinantes Pro, remoção de fundo, rotação, recorte, espelhamento, espessura de traço e borracha manual.
- **Extração de Tatuagem na Pele com IA (`internal/ai`)**:
  - Remoção de pele/pelos/fundo e redesenho em lineart puro (`#000000` em `#FFFFFF`) via Google Gemini (edição generativa + fallback Gemini Vision) ou Alibaba Qwen Vision.
  - Otimizações de custo: bypass determinístico (0 tokens) para desenhos em papel limpo, cache server-side por SHA-256 + `singleflight`, redução para JPEG Q80 ≤ 768 px nos fluxos Vision e telemetria de tokens.
- **Autenticação, Planos SaaS e Assinaturas (`internal/auth`, `internal/plan`, `internal/billing`)**:
  - Planos **Demo** (gratuito com marca d'água e 3 extrações de IA/dia), **Plus** (6 modos e IA ilimitada) e **Pro** (Estúdio HD 3×).
  - Autenticação Web segura por **cookies `HttpOnly; SameSite=Lax`** (`__Host-otzi_session` em HTTPS) + proteção **CSRF Double-Submit** (`X-CSRF-Token`), além de Bearer JWT para clientes de API.

---

## Segurança e Privacidade (Dados Sensíveis)

- **Extração por IA autenticada**: `POST /api/v1/stencil/{jobId}/extract-ai` exige usuário autenticado (`Bearer` JWT), bloqueando abuso de cota por spoofing de dispositivo anônimo (`X-Otzi-Client-Id`).
- **Hashing & Sessões**:
  - Senhas com **PBKDF2-HMAC-SHA256 (600.000 iterações)** e sal aleatório de 16 bytes (compatível com hashes legados de 210k iterações).
  - **JWT HS256 de curta duração (24 horas)** com renovação automática em `GET /api/v1/auth/me` e revogação imediata no servidor via `token_version` (`POST /api/v1/auth/logout`).
  - Persistência de sessão no aparelho via **`expo-secure-store`** (Keychain iOS / Keystore Android).
- **Proteção contra Decompression Bomb**: validação prévia de dimensões e pixels via `image.DecodeConfig` (máx. **8192 px** por eixo e **36 MP**) antes de alocar buffers `image.Decode`.
- **Isolamento multi-tenant**: IDs de sessão criptográficos de 128 bits, verificação de propriedade (`owner`) contra IDOR e cache de IA escopado por tenant.
- **LGPD & Rede**: exclusão permanente de conta em cascata (`DELETE /api/v1/auth/me`), validação rigorosa de configuração em `OTZI_ENV=production`, `HSTS`, cabeçalhos de segurança e parser de proxy confiável (`OTZI_TRUSTED_PROXIES`).

---

## Estrutura do Repositório

```text
otzi-tatto-app/
├── cmd/api/                 # Ponto de entrada do servidor HTTP e wiring de dependências
├── internal/
│   ├── ai/                  # Extratores Gemini / Qwen + otimização e telemetria de tokens
│   ├── auth/                # Registro, login, PBKDF2-600k, JWT HS256 24h e revogação
│   ├── billing/             # Integração RevenueCat (webhook idempotente + REST sync)
│   ├── db/                  # Pool PostgreSQL (pgx/v5) e migrações SQL embutidas
│   ├── http/                # Handlers REST, rate limiter, middlewares de segurança
│   ├── plan/                # Entitlements Demo/Plus/Pro e controle de cota diária
│   ├── stencil/             # Pipeline 1-bit, filtros morfológicos, CLAHE, dithering
│   └── store/               # JobStore em memória (TTL/LRU) e cache de IA SHA-256
├── web/                     # React 19 + Vite + Tailwind v4 PWA (Mesa de Luz Digital)
│   └── src/features/        # capture, studio (Compare/Canvas), auth, paywall, sac
├── mobile/                  # App Expo legado (mantido para referência)
│   ├── features/            # Telas: splash, capture, preview, paywall, auth
│   └── lib/                 # Cliente API, SecureStore, RevenueCat SDK, métricas/export
├── Dockerfile               # Build multi-stage Go estático (Alpine 3.21, usuário não-root)
├── docker-compose.yml       # Stack local Postgres 16 + API
└── .github/workflows/ci.yml # Pipeline CI (Go + Postgres, Docker build, Mobile check)
```

---

## Início Rápido (Backend com Docker Compose)

1. Copie as variáveis de ambiente:
   ```bash
   cp .env.example .env
   ```
2. Preencha no `.env` ao menos `OTZI_GEMINI_API_KEY` (opcional para IA) e `OTZI_JWT_SECRET` (obrigatório quando `OTZI_ENV=production`).
3. Suba o banco e a API:
   ```bash
   docker compose up -d --build
   ```
4. Verifique a saúde do serviço:
   ```bash
   curl http://127.0.0.1:8080/health
   ```

---

## Principais Variáveis de Ambiente

| Variável | Descrição | Padrão / Exemplo |
| --- | --- | --- |
| `OTZI_ENV` | Modo do servidor (`development` ou `production`) | `development` |
| `PORT` | Porta HTTP da API | `8080` |
| `DATABASE_URL` | String de conexão PostgreSQL (opcional; usa JSON local se omitida) | `postgres://otzi:...@127.0.0.1:5433/otzi?sslmode=disable` |
| `OTZI_JWT_SECRET` | Segredo HMAC-SHA256 dos tokens (min. 32 bytes em produção) | — |
| `ALLOWED_ORIGINS` | Lista CORS separada por vírgula | — |
| `OTZI_TRUSTED_PROXIES` | CIDRs/IPs de reverse proxies confiáveis para `X-Forwarded-For` | — |
| `OTZI_AI_PROVIDER` | Provedor (`auto`, `gemini`, `gemini_vision`, `qwen_vision`) | `auto` |
| `OTZI_GEMINI_API_KEY` | Chave da API Google Gemini | — |
| `OTZI_BILLING_MODE` | `mock` (dev) ou `revenuecat` (produção) | `mock` |
| `OTZI_REVENUECAT_WEBHOOK_AUTH` | Token Bearer esperado no webhook RevenueCat | — |
| `OTZI_REVENUECAT_API_KEY` | Chave secreta v1 do RevenueCat para `/api/v1/billing/sync` | — |

No aplicativo mobile (`mobile/.env`):

- `EXPO_PUBLIC_API_URL`: URL base da API acessível pelo emulador/dispositivo.
- `EXPO_PUBLIC_REVENUECAT_IOS_KEY` / `EXPO_PUBLIC_REVENUECAT_ANDROID_KEY`: chaves públicas do SDK RevenueCat.

---

## Desenvolvimento Mobile (Expo)

```bash
cd mobile
npm install
npx expo start
```

> **Nota sobre módulos nativos:** o app declara `expo-secure-store` e `react-native-purchases` em `mobile/package.json`. Para testar compras in-app reais na App Store / Google Play e Keychain nativo fora do fallback de desenvolvimento, gere um **Development Build** com `npx expo prebuild` ou **EAS Build**.

---

## Testes e Qualidade

### Backend (Go)

Com o PostgreSQL de desenvolvimento rodando na porta `5433` (`docker compose up -d postgres`):

```bash
OTZI_TEST_DATABASE_URL="postgres://otzi:otzi_dev_change_me@127.0.0.1:5433/otzi?sslmode=disable" \
  go vet ./... && \
OTZI_TEST_DATABASE_URL="postgres://otzi:otzi_dev_change_me@127.0.0.1:5433/otzi?sslmode=disable" \
  go test -race -count=1 ./internal/... ./cmd/...
```

### Mobile (ESLint + Prettier + TypeScript + Jest)

```bash
cd mobile
npm run check
```
