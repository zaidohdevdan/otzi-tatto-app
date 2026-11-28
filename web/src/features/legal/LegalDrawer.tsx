import { FileText, Mail, ShieldCheck, Trash2 } from 'lucide-react';
import clsx from 'clsx';
import { StudioDialog } from '@/components/StudioDialog';

export type LegalDoc = 'privacy' | 'terms';

export interface LegalDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  doc: LegalDoc;
  onChangeDoc: (doc: LegalDoc) => void;
  onOpenAccount?: () => void;
}

const RAW_SUPPORT_EMAIL = (import.meta.env.VITE_SUPPORT_EMAIL ?? '').trim();
const SAFE_SUPPORT_EMAIL =
  RAW_SUPPORT_EMAIL.includes('@') &&
  !RAW_SUPPORT_EMAIL.includes('\r') &&
  !RAW_SUPPORT_EMAIL.includes('\n') &&
  !RAW_SUPPORT_EMAIL.includes('<') &&
  !RAW_SUPPORT_EMAIL.includes('>')
    ? RAW_SUPPORT_EMAIL
    : '';

export function LegalDrawer({
  open,
  onOpenChange,
  doc,
  onChangeDoc,
  onOpenAccount,
}: LegalDrawerProps) {
  return (
    <StudioDialog
      open={open}
      onOpenChange={onOpenChange}
      eyebrow="CONFORMIDADE LGPD · LEI Nº 13.709/2018"
      title={doc === 'privacy' ? 'PRIVACIDADE E DADOS' : 'TERMOS DE USO'}
      description="Transparência sobre processamento de imagens, pagamentos e direitos da sua conta."
    >
      <div className="space-y-3.5 text-xs leading-relaxed text-stone-300">
        <div className="grid grid-cols-2 gap-1 rounded-xl border border-white/[0.08] bg-black/40 p-1">
          {(
            [
              { id: 'privacy', label: 'Privacidade (LGPD)' },
              { id: 'terms', label: 'Termos de Uso' },
            ] as const
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => onChangeDoc(tab.id)}
              className={clsx(
                'otzi-pressable rounded-lg py-2 text-[11px] font-semibold uppercase tracking-wider transition-colors',
                doc === tab.id ? 'bg-[#ea580c] text-white' : 'text-stone-400'
              )}
            >
              {tab.label}
            </button>
          ))}
        </div>

        {doc === 'privacy' ? (
          <div className="space-y-3">
            <section className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5">
              <h3 className="flex items-center gap-2 font-semibold text-[#faf7f2]">
                <ShieldCheck className="h-4 w-4 shrink-0 text-emerald-400" />
                <span>1. Dados coletados e finalidade</span>
              </h3>
              <p className="mt-1.5 text-stone-300">
                Coletamos apenas nome (ou nome do estúdio), e-mail e senha
                criptografada (PBKDF2-SHA256 com 600.000 iterações) para
                autenticação, controle de créditos de IA e vínculo do seu plano.
                Não utilizamos rastreadores publicitários nem vendemos dados a
                terceiros.
              </p>
            </section>

            <section className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5">
              <h3 className="font-semibold text-[#faf7f2]">
                2. Suas artes e fotos (Retenção zero permanente)
              </h3>
              <p className="mt-1.5 text-stone-300">
                As imagens enviadas para gerar decalques permanecem
                exclusivamente em memória RAM temporária do servidor por no
                máximo <strong>30 minutos</strong> (ou são apagadas de imediato
                ao sair da conta), sem armazenamento permanente em banco ou
                disco.
              </p>
              <p className="mt-1.5 text-stone-400">
                Quando você aciona manualmente{' '}
                <strong className="text-stone-200">Extrair da pele (IA)</strong>{' '}
                ou{' '}
                <strong className="text-stone-200">Remover fundo (IA)</strong>,
                a imagem é transmitida via HTTPS criptografado ao provedor de IA
                configurado (Google Gemini) exclusivamente para gerar o
                estêncil.
              </p>
            </section>

            <section className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5">
              <h3 className="font-semibold text-[#faf7f2]">
                3. Pagamentos e segurança de sessão
              </h3>
              <p className="mt-1.5 text-stone-300">
                Pagamentos por Pix ou Cartão são processados diretamente em
                ambiente seguro do <strong>Mercado Pago</strong>. O Ötzi Tattoo
                não coleta nem armazena números de cartão de crédito. A sessão
                utiliza cookies protegidos{' '}
                <code className="rounded bg-black/50 px-1 py-0.5 text-[11px] text-orange-300">
                  HttpOnly
                </code>{' '}
                e proteção contra CSRF.
              </p>
            </section>

            <section className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5">
              <h3 className="flex items-center gap-2 font-semibold text-[#faf7f2]">
                <Trash2 className="h-4 w-4 shrink-0 text-red-400" />
                <span>4. Direitos do titular e exclusão imediata</span>
              </h3>
              <p className="mt-1.5 text-stone-300">
                Conforme a LGPD, você pode solicitar confirmação, correção ou
                eliminação total dos seus dados a qualquer momento direto pelo
                aplicativo em{' '}
                <strong className="text-stone-100">
                  Minha Conta → Segure para excluir conta (LGPD)
                </strong>
                . A exclusão remove usuário, histórico de assinaturas e
                contadores de uso imediatamente.
              </p>
              {onOpenAccount ? (
                <button
                  type="button"
                  onClick={() => {
                    onOpenChange(false);
                    onOpenAccount();
                  }}
                  className="otzi-pressable mt-2.5 inline-flex min-h-[36px] items-center gap-1.5 rounded-xl border border-white/[0.12] bg-black/40 px-3 text-[11px] font-semibold text-stone-200"
                >
                  Abrir Minha Conta
                </button>
              ) : null}
            </section>
          </div>
        ) : (
          <div className="space-y-3">
            <section className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5">
              <h3 className="flex items-center gap-2 font-semibold text-[#faf7f2]">
                <FileText className="h-4 w-4 shrink-0 text-orange-400" />
                <span>1. Objeto e funcionamento do serviço</span>
              </h3>
              <p className="mt-1.5 text-stone-300">
                O Ötzi Tattoo é uma ferramenta digital para conversão de artes e
                fotografias em estênceis/decalques térmicos de tatuagem. O plano{' '}
                <strong>Demo</strong> oferece prévias com marca d&apos;água e 2
                créditos de IA para avaliação; os planos pagos{' '}
                <strong>Plus</strong> e <strong>Pro</strong> liberam download em
                PNG limpo e franquias mensais maiores por ciclos de{' '}
                <strong>30 dias</strong>.
              </p>
            </section>

            <section className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5">
              <h3 className="font-semibold text-[#faf7f2]">
                2. Propriedade intelectual e responsabilidade
              </h3>
              <p className="mt-1.5 text-stone-300">
                Você mantém todos os direitos sobre as imagens enviadas e os
                decalques gerados, declarando possuir autorização ou licença das
                referências utilizadas no seu estúdio.
              </p>
            </section>

            <section className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5">
              <h3 className="font-semibold text-[#faf7f2]">
                3. Créditos de IA, pagamentos e disponibilidade
              </h3>
              <p className="mt-1.5 text-stone-300">
                Caso uma extração com IA falhe por indisponibilidade externa, o
                crédito reservado é estornado automaticamente para sua conta.
                Pagamentos aprovados via Mercado Pago liberam o acesso pelo
                período de 30 dias sem renovação automática oculta; reembolsos e
                estornos revogam o acesso proporcionalmente.
              </p>
            </section>

            <section className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5">
              <h3 className="font-semibold text-[#faf7f2]">4. Uso aceitável</h3>
              <p className="mt-1.5 text-stone-300">
                É proibido automatizar requisições em massa, tentar contornar
                limites de taxa/cotas ou enviar conteúdo ilícito. Contas que
                violem estas regras podem ser suspensas para preservar a
                estabilidade da plataforma.
              </p>
            </section>
          </div>
        )}

        <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] px-3.5 py-2.5 text-[11px] text-stone-400">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span>Encarregado (DPO) &amp; Suporte LGPD</span>
            {SAFE_SUPPORT_EMAIL ? (
              <a
                href={`mailto:${SAFE_SUPPORT_EMAIL}`}
                className="inline-flex items-center gap-1 font-semibold text-orange-300 underline decoration-orange-500/40 underline-offset-2"
              >
                <Mail className="h-3.5 w-3.5" />
                <span>{SAFE_SUPPORT_EMAIL}</span>
              </a>
            ) : (
              <span className="font-medium text-stone-300">
                Atendimento pelo canal SAC no app
              </span>
            )}
          </div>
        </div>
      </div>
    </StudioDialog>
  );
}
