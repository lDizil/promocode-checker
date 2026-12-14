import { Link } from '@tanstack/react-router'

import { KeyValueGrid, type KeyValueItem } from '@/common/ui/KeyValueGrid/index.ts'
import { SectionHeader } from '@/common/ui/SectionHeader/index.ts'

import styles from './privacy.module.css'

const PRIVACY_SUMMARY: KeyValueItem[] = [
  { label: 'Регистрация и профили', value: 'Не требуются — сервис работает без аккаунтов' },
  { label: 'Cookie', value: 'Только технические: тема (theme) и анонимная сессия (pc_guest)' },
  { label: 'Рекламные трекеры', value: 'Не используются' },
  { label: 'Вопросы по данным', value: 'privacy@rabochiy-kod.ru' },
]

/** Статическая страница футера `/privacy`. */
export function PrivacyPage() {
  return (
    <main className={styles.page}>
      <header className={styles.intro}>
        <h1 className="text-h1">Политика конфиденциальности</h1>
        <p className={`${styles.subtitle} text-body`}>
          «Рабочий код» в текущей версии работает без регистрации, аккаунтов и персональных профилей.
        </p>
      </header>

      <div className={styles.sections}>
        <section aria-labelledby="privacy-account">
          <SectionHeader id="privacy-account" title="Работа без регистрации" />
          <p className={`${styles.paragraph} text-body`}>
            Чтобы искать промокоды, копировать их, оставлять отзывы «Сработал» или «Не сработал» и присылать новые коды,
            создавать аккаунт не нужно. Мы не запрашиваем имя, телефон, электронную почту или платёжные данные.
          </p>
        </section>

        <section aria-labelledby="privacy-cookies">
          <SectionHeader id="privacy-cookies" title="Cookie и настройки темы" />
          <p className={`${styles.paragraph} text-body`}>
            Мы используем только две технические cookie: <code className={styles.code}>theme</code> — для сохранения
            выбранной темы оформления (системная, светлая или тёмная) при рендере страницы, и{' '}
            <code className={styles.code}>pc_guest</code> (<code className={styles.code}>HttpOnly</code>,{' '}
            <code className={styles.code}>SameSite=Lax</code>) — анонимную гостевую сессию со случайным токеном. На
            сервере хранится только криптографический хеш (SHA-256) токена для защиты от спама и накрутки без
            персональных данных и рекламного трекинга.
          </p>
        </section>

        <section aria-labelledby="privacy-submissions">
          <SectionHeader id="privacy-submissions" title="Передача кодов и переходы в магазины" />
          <p className={`${styles.paragraph} text-body`}>
            При отправке промокода через страницу <Link to="/submit">Прислать код</Link> мы сохраняем только название
            магазина, текст кода, условия акции и указанную ссылку на источник. Пожалуйста, не присылайте персональные
            или одноразовые коды, а также личные данные. Часть внешних ссылок на магазины — партнёрские; подробнее о
            маркировке и сортировке читайте на странице{' '}
            <Link to="/about/verification" hash="advertising">
              Как мы проверяем коды
            </Link>
            .
          </p>
        </section>

        <section aria-labelledby="privacy-summary">
          <SectionHeader id="privacy-summary" title="Коротко" />
          <KeyValueGrid items={PRIVACY_SUMMARY} />
        </section>
      </div>
    </main>
  )
}
