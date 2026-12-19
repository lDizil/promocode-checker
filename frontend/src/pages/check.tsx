import { Link } from '@tanstack/react-router'

import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { OfflineBanner } from '@/common/ui/OfflineBanner/index.ts'
import { SectionHeader } from '@/common/ui/SectionHeader/index.ts'
import { StepList, type StepListItem } from '@/common/ui/StepList/index.ts'
import { PublicCheckForm, PublicCheckResultCard, usePublicCheckFlow } from '@/modules/check/index.ts'
import { useConnectionStatus } from '@/modules/network/index.ts'

import styles from './check.module.css'

export interface PublicCheckPageProps {
  initialMerchant?: string
  initialCode?: string
}

const CHECK_HOW_STEPS: StepListItem[] = [
  {
    title: 'Собираем тестовую корзину',
    description: 'Открываем выбранный магазин без оплаты, оформления заказа и привязки карт',
    state: 'done',
    icon: icons.Package,
  },
  {
    title: 'Применяем промокод',
    description: 'Фиксируем размер скидки, условия акции или точную причину отказа магазина',
    state: 'done',
    icon: icons.ShieldCheck,
  },
  {
    title: 'Очищаем корзину',
    description: 'Показываем результат; в каталог код попадает только после отдельной отправки и модерации',
    state: 'current',
    icon: icons.Check,
  },
]

export function PublicCheckPage({ initialMerchant, initialCode }: PublicCheckPageProps) {
  const online = useConnectionStatus()
  const flow = usePublicCheckFlow()
  const loadError = flow.merchantsQuery.isError
    ? 'Не удалось получить список доступных магазинов. Попробуйте обновить страницу.'
    : null

  return (
    <>
      {!online && <OfflineBanner message="Нет соединения. Онлайн-проверка промокодов недоступна в офлайне" />}
      <main className={styles.page}>
        <div className={styles.main}>
          <header className={styles.intro}>
            <h1 className="text-h1">Проверить код</h1>
            <p className={`${styles.subtitle} text-body-sm`}>
              Проверим промокод в реальной корзине магазина без оплаты и покажем скидку или причину отказа
            </p>
          </header>

          {flow.activeCheck ? (
            <PublicCheckResultCard
              check={flow.activeCheck}
              merchantSlug={flow.activeMerchantSlug}
              pollError={flow.pollError}
              onRetryPoll={flow.retryPoll}
              onReset={flow.resetCheck}
            />
          ) : (
            <PublicCheckForm
              merchantsData={flow.merchantsQuery.data}
              loading={flow.merchantsQuery.isPending}
              loadError={loadError}
              onRetryLoad={() => {
                void flow.merchantsQuery.refetch()
              }}
              initialMerchant={initialMerchant}
              initialCode={initialCode}
              pending={flow.submitPending}
              offline={!online}
              submitError={flow.submitError}
              retrySecondsRemaining={flow.retrySecondsRemaining}
              onSubmit={flow.startCheck}
              onClearError={flow.clearSubmitError}
            />
          )}
        </div>

        <aside className={styles.aside} aria-label="Как проходит проверка">
          <SectionHeader title="Как проходит проверка" className={styles.asideHeader} />
          <StepList label="Как проходит проверка" steps={CHECK_HOW_STEPS} />
          <GotchaNote tone="neutral" icon={icons.ShieldAlert} showTitle={false}>
            Персональные и одноразовые промокоды не проверяем, чтобы они не сгорели в тестовой корзине.
          </GotchaNote>
          <Link className={`${styles.asideLink} text-body-sm-strong`} to="/about/verification">
            Подробнее о проверке →
          </Link>
        </aside>
      </main>
    </>
  )
}
