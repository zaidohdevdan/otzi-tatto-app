# ÖTZI TATTOO — DIRETRIZES DO PROJETO

## 1. Produto
App mobile que converte a foto de uma arte em decalque (stencil) de alta fidelidade e o imprime em impressora térmica via Bluetooth.
- **Tagline:** "Do celular para a pele. Sem Photoshop."
- **Promessa:** "Fidelidade ao seu traço, sem interpretação de IA."
- **Público:** tatuadores de line art, flash tradicional, lettering e traço definido.

## 2. Princípios inegociáveis
1. **Sem IA generativa ou de visão no MVP.** Proibido OpenAI, Gemini ou similares. Processamento 100% determinístico.
2. **Fidelidade ao traço:** nenhuma etapa pode redesenhar, suavizar em excesso ou "interpretar" a arte.
3. **Velocidade:** foto → preview em até ~2 s.
4. **Zero fricção:** no máximo 3 toques da captura à impressão.

## 3. Stack
| Camada | Tecnologia |
|---|---|
| Mobile | React Native + Expo (Development Build), TypeScript strict |
| Backend | Go (Gin ou Chi), PostgreSQL |
| Impressão | `react-native-bluetooth-escpos-printer` (ESC/POS) |
| UI | NativeWind + componentes NativeShad |

## 4. Arquitetura
- Mobile organizado por feature: `/features/capture`, `/features/preview`, `/features/print`, `/components/ui`, `/lib`.
- Backend: `/cmd/api`, `/internal/stencil`, `/internal/http`, `/internal/store`.
- Código tipado, sem `any`; erros tratados com mensagens claras ao usuário.

## 5. Stencil Engine (Go)

### 5.1 Pipeline determinístico (ordem obrigatória)
1. **Decodificar** e corrigir orientação (EXIF).
2. **Redimensionar** para a largura da impressora (58 mm = 384 px; 80 mm = 576 px), mantendo proporção.
3. **Escala de cinza.**
4. **Normalizar iluminação:** estimar o fundo (blur grande) e dividir a imagem por ele.
5. **Realce de traço:** unsharp mask leve. Proibido blur forte.
6. **Binarizar:**
   - Padrão: **Otsu**.
   - Fallback automático para **Sauvola** (limiar local) quando a proporção de pixels pretos ficar fora de 3%–40%.
7. **Limpeza:** remover componentes conectados menores que N px (N proporcional à resolução). Proibido abertura/fechamento morfológico agressivo.
8. **Saída:** PNG 1-bit pronto para ESC/POS.

### 5.2 Etapas opcionais (sempre sugeridas, nunca impostas)
- **Correção de perspectiva:** detectar bordas da folha (Canny + contornos) e sugerir recorte. O usuário pode ajustar ou recusar.
- **Modo "Sombreado":** dithering (Floyd-Steinberg ou Atkinson) para artes com tons de cinza. Rotulado separadamente; line art usa binarização pura.

### 5.3 Parâmetros expostos ao usuário (preview)
- Slider de limiar, inverter, espessura do traço (dilatação de 1 px).
- Alterar parâmetros reprocessa só as etapas 6–8, sem reenviar a imagem.

### 5.4 Restrições
- **Proibido** qualquer API ou modelo de IA/visão computacional treinado.
- Processamento ≤ ~2 s em imagem de 12 MP (redimensionar cedo).
- Limite de upload: 10 MB; timeout de processamento por requisição.
- Funções puras por etapa, para testar individualmente.

### 5.5 Testes
- Conjunto de 20–30 fotos reais em `/internal/stencil/testdata`: boa luz, sombra, papel amassado, lápis claro, lettering, flash colorido.
- Teste de regressão compara a saída com imagens de referência aprovadas (tolerância por diferença de pixels).
- Todo ajuste de parâmetro deve rodar contra esse conjunto antes de ser aceito.

### 5.6 Bibliotecas
- Base em Go puro (`image`, `image/png`): Otsu, Sauvola, imagem integral e componentes conectados.
- `gocv` (OpenCV) apenas para as etapas opcionais (Canny, perspectiva).

## 6. Print Adapter (Mobile)
- Receber a imagem binarizada, parear/conectar via Bluetooth e enviar comandos ESC/POS em raster.
- Tratar: permissões (Android 12+ BLUETOOTH_SCAN/CONNECT), impressora desconectada, papel acabando, falha no meio da impressão (opção de reimprimir).
- Lembrar a última impressora usada.
- Preferir transporte binário/multipart a Base64 para reduzir payload.

## 7. Fluxo de telas
1. **Home:** botão principal "Tirar foto da arte"; secundário "Escolher da galeria".
2. **Preview:** decalque em fundo **branco puro** ocupando a maior parte da tela. Ações: "Refazer" (outline) e "Imprimir" (preenchido, laranja).
3. **Impressão:** estado de progresso, sucesso e erro com ação de repetir.

Ajustes mínimos no preview: limiar (slider) e inverter.

## 8. Design System
**Direção:** dark, utilitário, profissional, com atitude. A arte é a protagonista da tela.
- **Referências:** Tattofy UI Kit (tipografia ousada, contraste) e The Black Space (minimalismo escuro).
- **Cores (NativeWind):**
  - Fundo: `bg-zinc-950`; superfícies: `bg-zinc-900`
  - Destaque: `bg-orange-600`, **só** em CTA principal e ícones ativos
  - Texto: `text-white` (títulos), `text-zinc-400` (secundário)
- **Tipografia:** títulos em `Bebas Neue`, `Oswald` ou `Anton` (caixa alta); corpo em `Inter`.
- **Componentes:** `rounded-lg`, estado de toque com opacidade, alvos de toque ≥ 48 dp, botões principais na metade inferior (thumb-friendly).
- **Motion:** fade-in e spinner curtos; nada lúdico.
- **Acessibilidade:** contraste mínimo WCAG AA, labels de acessibilidade em todos os botões.

## 9. Microcopy
Tom direto, profissional e confiante.
- "Imprimir", não "Clique aqui para imprimir".
- Loading: "Preparando decalque…" (nunca mencionar IA como processo).
- Selo na tela: "Sem IA: 100% fiel ao seu traço original".

## 10. Critérios de aceite do MVP
- [ ] Foto → preview em ≤ ~2 s em aparelho intermediário.
- [ ] Impressão funcional em impressora térmica 58 mm (hardware físico).
- [x] Nenhuma chamada a serviço de IA no código.
- [x] Fluxo completo em ≤ 3 toques (`HomeScreen` → `PreviewScreen` → `PrintScreen`).
- [x] Erros de Bluetooth tratados com mensagem e ação (`PrintAdapterError` + `PrintScreen`).

## 11. Tasks finalizadas e status atual

### Finalizadas (`mobile/`)
- [x] **Inicialização do app mobile:** Expo + TypeScript strict, NativeWind (`global.css`, `tailwind.config.js`), carregamento das fontes `Bebas Neue` e `Inter` em `mobile/App.tsx`.
- [x] **Design System / UI (`mobile/components/ui/`):** componentes `Badge` (incluindo variantes `success`/`warning`/`error`), `Button`, `Card` e `Text` seguindo paleta dark (`bg-zinc-950` / `bg-zinc-900`) e CTA laranja (`bg-orange-600`).
- [x] **Feature Capture (`mobile/features/capture/`):** `HomeScreen.tsx` e `useCapture.ts` com captura via câmera e galeria (`expo-image-picker` com recorte/enquadramento imediato) e selo "Sem IA: 100% fiel ao seu traço original".
- [x] **Feature Preview (`mobile/features/preview/`):** `PreviewScreen.tsx` com decalque em fundo branco puro, 3 modos clássicos (`Traço`, `Sombreado`, `Contorno`) + 3 níveis Pro (`Nível 1 · Linha`, `Nível 2 · Sombra` 3/4 zonas, `Nível 3 · Realismo`), seleção de papel (`Térmico` padrão / `Stencil` hectográfico), espelhar, girar, remover fundo, recorte, largura/tamanho físico em `cm`, indicador colorido de cobertura de tinta (`Ótimo` / `Médio` / `Pesado`), "Refazer", "Imprimir", download na galeria e compartilhamento (`mobile/lib/stencilExport.ts`).
- [x] **Cliente da API de Stencil (`mobile/lib/stencilApi.ts`):** validação de limite de 10 MB, envio `multipart/form-data` para `/api/v1/stencil` (`expo-file-system` `File`), reprocessamento JSON em `/api/v1/stencil/{jobId}/reprocess` e leitura de headers (`X-Stencil-Algorithm`, `X-Stencil-Source`, `X-Stencil-Ink-Pct`, `X-Stencil-Height-Px`).
- [x] **Feature Print (`mobile/features/print/`):** `PrintScreen.tsx` (com dimensão física em `cm` no cabeçalho) e `printAdapter.ts` com solicitação de permissões Bluetooth Android 12+ (`BLUETOOTH_SCAN` / `BLUETOOTH_CONNECT`), listagem de impressoras pareadas, memória da última impressora usada, envio ESC/POS e tratamento de erros com ação de repetir.
- [x] **Qualidade e testes automatizados (`mobile/`):** `npm run check` passando (`expo lint`, `prettier --check`, `tsc --noEmit` e Jest cobrindo `HomeScreen`, `PreviewScreen`, `PrintScreen`, `printAdapter`, `stencilApi`, `stencilExport` e `stencilMetrics`).

### Finalizadas (Backend Go e Golden Set)
- [x] **Stencil Engine (`internal/stencil/`):** pipeline 100% determinístico em Go puro com correção de orientação EXIF (`exif.go`), redução por área sem aliasing + auto-recorte de barras de screenshot + classificação automática de fonte (`paper`/`flash`/`photo`) + `BilateralGray` + `CLAHE`/`StretchPercentileGray` em resolução de trabalho `2×` (`prep.go`, `engine.go`), modos clássicos + remoção estrita de fundo externo (`filters.go`, `pipeline.go`), **Nível 1 · Linha** por Structure Tensor + FDoG + afinamento Zhang-Suen + espessura uniforme (`flow.go`), **Nível 2 · Sombra** com posterização Multi-Otsu, isocontornos tracejados e hachura + `HollowSolidMasses` (`shadow.go`), e **Nível 3 · Realismo** com matriz Blue-Noise 32×32 Void-and-Cluster, pontilhado agrupado `2×2 px` e teto de cobertura (`realism.go`).
- [x] **Job Store (`internal/store/job_store.go`):** cache em memória com TTL, limite de capacidade e orçamento de memória em bytes (512 MB com descarte FIFO) e cancelamento cooperativo por `context.Context`.
- [x] **API HTTP (`internal/http/handler.go`, `cmd/api/main.go`):** endpoints `GET /health`, `POST /api/v1/stencil` (limite de 10 MB, timeout e CORS) e `POST /api/v1/stencil/{jobId}/reprocess` expondo `mode`, `paper`, `mirror`, `shadow_levels`, `rotate_deg`, `remove_bg`, `scale_pct`, `stroke_width` e `crop`.
- [x] **Testes, Benchmark e Golden Set Real:** `go test ./internal/...` cobrindo `internal/stencil`, `internal/store` e `internal/http`, incluindo golden set real (`tiger_photo.jpg` e `skull_flash.png` em `internal/stencil/testdata/`) com métricas determinísticas de IoU, F1 tolerante, cobertura de tinta, raio sólido máximo (`HollowSolidMasses`) e retenção mínima de traços com `RemoveBg`.

### Pendentes
- [ ] **Expandir conjunto de regressão (`internal/stencil/testdata`):** ampliar das imagens atuais (`tiger_photo.jpg`, `skull_flash.png`) para 20–30 fotos variadas (lápis claro, papel amassado, lettering, pouca luz).
- [ ] **Impressora térmica física:** instalar/vincular `react-native-bluetooth-escpos-printer` no Development Build e validar impressão real em 58 mm / 80 mm.
- [ ] **Validação em aparelho intermediário:** confirmar foto → preview em ≤ ~2 s ponta a ponta em rede local sem throttling de túnel.

---

## Prompt inicial sugerido

> Atue como desenvolvedor React Native sênior e designer de UI. Seguindo estritamente a skill do projeto, inicialize o app com Expo + TypeScript, configure o NativeWind e crie a HomeScreen com os componentes NativeShad, paleta dark e CTA laranja. Estruture as pastas por feature.
