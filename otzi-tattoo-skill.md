# ÖTZI TATTOO — DIRETRIZES E ARQUITETURA DO PROJETO

> Documento sincronizado com o estado real do código-fonte (`web/`, `internal/`, `cmd/api/`). Sempre consulte a implementação vigente como fonte final da verdade.

---

## 1. Produto e Proposta

Estúdio digital de preparação de decalques (stencil) para tatuadores em formato **Web PWA (`web/`)** conectado a um backend **Go 1.25 + PostgreSQL 16**, combinando conversão 1-bit determinística (alta fidelidade ao traço) com recursos opcionais de **extração da pele e remoção de fundo por IA**.

- **Tagline na Home:** *"Fidelidade máxima ao seu traço original. Do celular para o decalque em segundos."*
- **Público:** tatuadores que precisam transformar fotos na pele, flashes ou desenhos no papel em decalques limpos prontos para impressão térmica ou transferência hectográfica.

---

## 2. Princípios de Engenharia e UI/UX

1. **Arte como protagonista:** na tela do estúdio (`StencilStudio`), o canvas ocupa a maior área útil da viewport (`100dvh`), sem cards inflados nem banners redundantes empurrando a arte para fora da tela.
2. **Responsividade extrema (360px+):** todo cabeçalho, barra de visualização e faixa de estilos deve caber em largura mobile estreita (ex.: Samsung Galaxy A55 ~360px) sem quebra de linha inesperada, saltos verticais de layout (zero CLS) ou sobreposição entre badges e controles.
3. **Zero fricção na captura:** suporte a câmera traseira (`capture="environment"`), galeria/arquivo, drag & drop desktop, `Ctrl+V` global e galeria compacta de 3 exemplos do estúdio.
4. **Feedback tátil sem ruído:** animações curtas em CSS/GPU (`--ease-out`, `.otzi-pressable`), sem `transition: all`, respeitando `prefers-reduced-motion` e mantendo alvos de toque confortáveis (CTAs principais >= 48px; controles utilitários alinhados em linha única).
5. **Segurança e performance primeiro:** zero tokens ou dados sensíveis em `localStorage`/`sessionStorage`; carregamento sob demanda via `React.lazy` para manter o chunk inicial do PWA leve (< 350 kB).

---

## 3. Stack Vigente

| Camada | Tecnologias Reais |
| --- | --- |
| **Web PWA (`web/`)** | React 19, TypeScript strict, Vite 8, Tailwind CSS v4, `vite-plugin-pwa` (Workbox), `lucide-react`, `vaul`, `sonner`, Vitest + Testing Library |
| **Backend (`cmd/api`, `internal/`)** | Go 1.25 (`net/http` stdlib), PostgreSQL 16 (`pgx/v5` + migrações SQL embutidas `001`–`004`), rate limiter por IP/proxy |
| **Motor de Imagem & IA** | Pipeline determinístico 1-bit (`internal/stencil`) + Google Gemini / Alibaba Qwen Vision (`internal/ai`) |
| **Billing & Planos** | Catálogo Demo/Plus/Pro (`internal/plan`), Webhook/Sync RevenueCat (`internal/billing`) |
| **Legado (`mobile/`)** | App React Native + Expo mantido para referência e validado no CI |

---

## 4. Arquitetura e Fluxo das Telas (`web/src/`)

- **`App.tsx`:** orquestra rotas (`home` | `studio`), hidratação de sessão segura via `fetchMe()`, estado de parâmetros, cache de jobs IA/fundo e carregamento lazy (`React.lazy` + `<Suspense>`) de `StencilStudio`, `AuthDrawer`, `PaywallDrawer` e `SacDrawer` (com pré-carregamento do estúdio ao iniciar captura).
- **`features/capture/HomeCapture.tsx`:** cabeçalho minimalista (`ATELIÊ` / `ATELIÊ DIGITAL PWA`, `SAC`, `Entrar`, `Assinar`/`DEMO · Assinar`, botão opcional de instalação PWA), emblema (`OtziLogo`), dropzone tátil e faixa horizontal de 3 exemplos (`Leão P&B`, `Rosa & Adaga`, `Mandala Fine`).
- **`features/studio/StencilStudio.tsx`:**
  - **Top bar com altura travada (`h-9` / `h-10` interna dentro de `safe-top`):** `Refazer`, título truncado do estilo ativo + badge `IA`/`HD`, subtítulo em linha única com medidas em `cm` e cobertura de tinta (`% tinta · rótulo`).
  - **Canvas Stage (`StencilCanvas.tsx`):** container flex vertical isolando o palco de edição (`BeforeAfterCompare`, imagem do decalque, camada SVG da borracha com Pointer Capture, badge `Arraste para apagar`) da faixa inferior acoplada `demo-lock-strip` (`Prévia Demo · Destravar PNG`), garantindo ausência total de sobreposição.
  - **Barra de visualização (linha única sem scrollbar visual `.no-scrollbar`):** `Antes/Depois`, Zoom (`1×` / `1,6×`) e simulador de superfície em 0 ms (`Papel` | `Carbono Roxo` | `Dark`).
  - **Barra de IA + Inspetor em abas:** botões compactos `Extrair da pele (IA)` e `Fundo IA` + contador de cota (`IA: X/Y`); abas `Refino` (faixa horizontal de 6 estilos + slider de limiar logo abaixo), `Ajustes` (rotação, espelho, espessura de traço, largura física em cm, fundo) e `Borracha` (ponta milimétrica + desfazer/limpar).
  - **Barra de exportação fixa:** `Compartilhar` (`navigator.share` / clipboard) e `Baixar PNG` (bloqueados em modo Demo abrindo o Paywall).
- **`lib/stencilApi.ts`:** cliente HTTP com `credentials: 'include'`, CSRF `X-CSRF-Token` lido de `otzi_csrf`, ID anônimo efêmero em memória (`X-Otzi-Client-Id`), e `hasSessionCookie()` para evitar chamadas especulativas `401` em visitantes sem sessão.

---

## 5. Motor de Stencil (`internal/stencil`) e IA (`internal/ai`)

- **6 Modos expostos no estúdio:** `bw_realism`, `color_realism`, `stipple`, `studio_line`, `blackwork`, `dotwork`.
- **Reprocessamento rápido:** alterações de modo, limiar, escala física, traço, rotação, recorte e borracha reusam o `jobId` já armazenado no `JobStore` (`TTL 30m`, capacidade `200` jobs) sem reenviar a imagem original.
- **Operações IA autenticadas (`extract-ai` e `remove-bg`):** exigem sessão autenticada, reservam cota antes da chamada ao provedor (com estorno automático em falha) e distinguem qualidade padrão vs **HD Pro 3×**.

---

## 6. Planos SaaS, Auth e Segurança (`internal/plan`, `internal/auth`, `internal/http`)
Nota: `esses planos podem ser revistos a qualquer momento`
- **Catálogo oficial (`internal/plan/plan.go`):**
  - `demo` (`Grátis`): marca d'água, PNG bloqueado para export, **2 créditos de IA (lifetime)**.
  - `plus` (`R$ 29,90/mês`): sem marca d'água, export liberado, **60 créditos de IA/mês (máx. 8/dia)**.
  - `pro` (`R$ 59,90/mês`): tudo do Plus + **IA HD 3×**, **180 créditos de IA/mês (máx. 20/dia)**.
- **Autenticação & Proteções:** cookies `HttpOnly; SameSite=Lax` (`__Host-otzi_session` em HTTPS), CSRF Double-Submit em mutações web autenticadas, JWT HS256 (24h) com `token_version` revogável, exclusão LGPD em cascata (`DELETE /api/v1/auth/me`) e validação obrigatória de secrets/TLS/CORS/billing em `OTZI_ENV=production`.

---

## 7. Design System (`web/src/index.css`)

- **Paleta Darkroom:**
  - Fundo base: `--bg-obsidian` (`#070607`)
  - Superfícies elevadas: `--surface-raised` (`#0f0d10`), `--surface-elevated` (`#161318`) e `.studio-panel`
  - Texto principal: `--ink-bone` (`#faf7f2`); secundário: `stone-300` / `stone-400` / `stone-500`
  - Acento tátil: `--ember` (`#ea580c`) para CTAs ativos e foco; `--crimson` (`#dc2626`) para alertas/destrutivos
- **Tipografia:** `--font-display` (`Bebas Neue`, caixa alta para marca e títulos) + `--font-sans` (`Inter`, corpo e controles com `tabular-nums`).
- **Curvas e utilitários CSS:** `--ease-out`, `--ease-drawer`, `.otzi-pressable`, `.otzi-state-blur`, `.otzi-hero-enter`, `.no-scrollbar`, `.safe-top`, `.safe-bottom`.

---

## 8. Rotina Obrigatória de Verificação

Antes de concluir qualquer mudança:

- **Web (`web/`):** `cd web && npm run format && npm run check` (Prettier + ESLint + `tsc --noEmit` + Vitest + Vite PWA build)
- **Backend (`Go`):** `go vet ./... && go test -count=1 ./internal/... ./cmd/...`
- **Mobile legado (`mobile/`):** `cd mobile && npm run check` (quando alterado)
