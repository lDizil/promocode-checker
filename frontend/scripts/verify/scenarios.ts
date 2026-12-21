import type { Page } from 'playwright'

/**
 * Screens `pnpm verify:ui` renders on both sides (base and current code).
 * A new page or a new interactive state (drawer, sheet, toast) gets a scenario here in the same change.
 */
export interface Scenario {
  name: string
  path: string
  /** Limit to some viewports, e.g. a mobile-only drawer. */
  viewports?: ViewportName[]
  /** Real user input that brings the page into the state under test. */
  steps?: (page: Page) => Promise<void>
}

export type ViewportName = 'mobile' | 'desktop'

export const viewports: Record<ViewportName, { width: number; height: number }> = {
  mobile: { width: 390, height: 844 },
  desktop: { width: 1440, height: 900 },
}

export const themes = ['light', 'dark'] as const

async function loginAsDemoAdmin(page: Page): Promise<void> {
  await page.getByLabel('Bearer-токен').fill('demo-admin-token')
  await page.getByRole('button', { name: 'Войти в панель' }).click()
  await page.getByRole('heading', { name: 'Магазины', level: 1 }).waitFor()
}

async function loginAsDemoEditor(page: Page): Promise<void> {
  await page.getByLabel('Bearer-токен').fill('demo-editor-token')
  await page.getByRole('button', { name: 'Войти в панель' }).click()
}

export const scenarios: Scenario[] = [
  { name: 'home', path: '/' },
  { name: 'merchant', path: '/m/samokat' },
  { name: 'offer', path: '/m/samokat/o/o1' },
  { name: 'submit', path: '/submit' },
  { name: 'check', path: '/check' },
  {
    name: 'check-applied',
    path: '/check',
    steps: async (page) => {
      await page.getByLabel('Промокод').fill('CACHED300')
      await page.getByRole('button', { name: 'Проверить код' }).click()
      await page.getByText('Применился').waitFor()
    },
  },
  { name: 'verification', path: '/about/verification' },
  { name: 'not-found', path: '/m/unknown-shop' },
  {
    name: 'menu-open',
    path: '/m/samokat',
    viewports: ['mobile'],
    steps: async (page) => {
      await page.getByRole('button', { name: 'Меню' }).click()
      await page.getByRole('dialog').waitFor()
    },
  },
  { name: 'catalog', path: '/catalog' },
  { name: 'catalog-free', path: '/catalog/free' },
  { name: 'search', path: '/search?q=%D1%8F%D0%BD%D0%B4%D0%B5%D0%BA%D1%81' },
  { name: 'offer-free', path: '/m/yandex-cloud/o/f1' },
  {
    name: 'admin-login',
    path: '/admin/merchants',
    steps: async (page) => {
      await page.getByRole('heading', { name: 'Вход в админку', level: 1 }).waitFor()
    },
  },
  {
    name: 'admin-merchants',
    path: '/admin/merchants',
    steps: async (page) => {
      await loginAsDemoAdmin(page)
      await page.getByRole('link', { name: 'Самокат' }).first().waitFor()
    },
  },
  {
    name: 'admin-archive-dialog',
    path: '/admin/merchants',
    steps: async (page) => {
      await loginAsDemoAdmin(page)
      await page.getByRole('link', { name: 'Самокат' }).first().waitFor()
      await page.getByRole('button', { name: 'В архив', exact: true }).first().click()
      await page.getByRole('alertdialog').waitFor()
    },
  },
  {
    name: 'admin-merchant-detail',
    path: '/admin/merchants/11111111-1111-4111-8111-111111111101',
    steps: async (page) => {
      await page.getByLabel('Bearer-токен').fill('demo-admin-token')
      await page.getByRole('button', { name: 'Войти в панель' }).click()
      await page.getByRole('heading', { name: 'Самокат', level: 1 }).waitFor()
      await page.getByText('SAMOKAT300', { exact: true }).waitFor()
    },
  },
  {
    name: 'admin-promo-drawer',
    path: '/admin/merchants/11111111-1111-4111-8111-111111111101',
    steps: async (page) => {
      await page.getByLabel('Bearer-токен').fill('demo-admin-token')
      await page.getByRole('button', { name: 'Войти в панель' }).click()
      await page.getByText('SAMOKAT300', { exact: true }).waitFor()
      await page.getByRole('button', { name: 'Редактировать', exact: true }).first().click()
      await page.getByRole('dialog').waitFor()
    },
  },
  {
    name: 'offer-feedback-sheet',
    path: '/m/samokat/o/o1',
    steps: async (page) => {
      await page.getByRole('button', { name: 'Нет', exact: true }).first().click()
      await page.getByRole('dialog', { name: 'Что пошло не так?' }).waitFor()
    },
  },
  {
    name: 'submit-duplicate',
    path: '/submit?m=samokat',
    steps: async (page) => {
      await page.getByLabel('Промокод').fill('SAMOKAT300')
      await page.getByText(/Такой код уже есть/).waitFor()
    },
  },
  {
    name: 'admin-editor-submissions',
    path: '/admin/merchants',
    steps: async (page) => {
      await loginAsDemoEditor(page)
      await page.getByRole('heading', { name: 'Заявки на модерацию', level: 1 }).waitFor()
      await page.locator('tr:visible, article:visible').filter({ hasText: 'PERSONAL999' }).first().waitFor()
    },
  },
  {
    name: 'admin-publish-submission-drawer',
    path: '/admin/submissions',
    steps: async (page) => {
      await loginAsDemoEditor(page)
      const row = page.locator('tr:visible, article:visible').filter({ hasText: 'SELECTEL2027' }).first()
      await row.waitFor()
      await row.getByRole('button', { name: 'Опубликовать', exact: true }).click()
      await page.getByRole('dialog').waitFor()
    },
  },
  {
    name: 'admin-offers-editor',
    path: '/admin/offers',
    steps: async (page) => {
      await loginAsDemoEditor(page)
      await page.getByRole('heading', { name: 'Офферы каталога', level: 1 }).waitFor()
      await page.locator('tr:visible, article:visible').filter({ hasText: 'SAMOKAT300' }).first().waitFor()
    },
  },
  {
    name: 'admin-manual-check-drawer',
    path: '/admin/offers',
    steps: async (page) => {
      await loginAsDemoEditor(page)
      const row = page.locator('tr:visible, article:visible').filter({ hasText: 'SAMOKAT300' }).first()
      await row.waitFor()
      await row.getByRole('button', { name: 'Ручная проверка', exact: true }).click()
      await page.getByRole('dialog').waitFor()
    },
  },
  {
    name: 'admin-farm-check-drawer',
    path: '/admin/offers',
    steps: async (page) => {
      await loginAsDemoEditor(page)
      const row = page.locator('tr:visible, article:visible').filter({ hasText: 'SAMOKAT300' }).first()
      await row.waitFor()
      await row.getByRole('button', { name: /^(На ферме|Проверить на ферме)$/ }).click()
      await page.getByRole('dialog').waitFor()
    },
  },
  {
    name: 'admin-create-merchant-drawer',
    path: '/admin/offers',
    steps: async (page) => {
      await loginAsDemoEditor(page)
      await page.getByRole('heading', { name: 'Офферы каталога', level: 1 }).waitFor()
      await page.getByRole('button', { name: 'Создать магазин', exact: true }).click()
      await page.getByRole('dialog', { name: 'Создание магазина' }).waitFor()
    },
  },
  {
    name: 'admin-create-offer-drawer',
    path: '/admin/offers',
    steps: async (page) => {
      await loginAsDemoEditor(page)
      await page.getByRole('heading', { name: 'Офферы каталога', level: 1 }).waitFor()
      await page.getByRole('button', { name: 'Добавить оффер', exact: true }).click()
      await page.getByRole('dialog', { name: 'Создание оффера' }).waitFor()
    },
  },
  {
    name: 'admin-farm-check-result',
    path: '/admin/offers',
    steps: async (page) => {
      await loginAsDemoEditor(page)
      await page.getByRole('heading', { name: 'Checker Farm', level: 2 }).waitFor()
      const row = page.locator('tr:visible, article:visible').filter({ hasText: 'FREESHIP' }).first()
      await row.waitFor()
      await row.getByRole('button', { name: 'Проверить на ферме', exact: true }).click()
      const dialog = page.getByRole('dialog')
      await dialog.waitFor()
      await dialog.getByRole('button', { name: 'Запустить проверку', exact: true }).click()
      await dialog
        .getByText('Не удалось проверить · Магазин запросил капчу (антибот-проверка)')
        .waitFor({ timeout: 15_000 })
    },
  },
]
