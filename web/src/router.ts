import { createRouter, createWebHistory, type RouteMeta, type RouteRecordRaw } from 'vue-router'
import type { Schemas } from './api/client'
import NotFoundPage from './pages/NotFoundPage.vue'
import SignInPage from './pages/SignInPage.vue'
import { useSessionStore } from './stores/session'

declare module 'vue-router' {
  interface RouteMeta {
    /** Message key of the page's name, for its heading and the browser tab. */
    title: string
    /** Can be opened without signing in. */
    public?: boolean
    /** Only in the navigation of administrators. */
    administrators?: boolean
    /** Only in the navigation of people with this permission. */
    permission?: Schemas['Permission']
    /** Shows how many requests wait for the person. */
    count?: boolean
    /** Only in the navigation of people who may see others. */
    others?: boolean
    /** Only in the navigation of people who manage job openings or are on a hiring team. */
    jobs?: boolean
    /** Only in the navigation of people who have something on the page about reviews. */
    reviews?: boolean
  }
}

/** Pages in the navigation, in order. */
export const navigation: (RouteRecordRaw & { meta: RouteMeta })[] = [
  { path: '/', meta: { title: 'nav.home' }, component: () => import('./pages/HomePage.vue') },
  { path: '/directory', meta: { title: 'directory.title' }, component: () => import('./directory/DirectoryPage.vue') },
  { path: '/people', meta: { title: 'people.title' }, component: () => import('./people/PeoplePage.vue') },
  { path: '/time-off', meta: { title: 'timeOff.title' }, component: () => import('./timeoff/TimeOffPage.vue') },
  { path: '/goals', meta: { title: 'goals.title' }, component: () => import('./goals/GoalsPage.vue') },
  { path: '/reviews', meta: { title: 'reviews.title', reviews: true }, component: () => import('./reviews/ReviewsPage.vue') },
  { path: '/hiring', meta: { title: 'hiring.title', jobs: true }, component: () => import('./hiring/HiringPage.vue') },
  { path: '/away', meta: { title: 'away.title' }, component: () => import('./away/AwayPage.vue') },
  { path: '/holidays', meta: { title: 'holidays.title' }, component: () => import('./holidays/HolidaysPage.vue') },
  { path: '/reports', meta: { title: 'reports.title', others: true }, component: () => import('./reports/ReportsPage.vue') },
  { path: '/approvals', meta: { title: 'approvals.title', count: true }, component: () => import('./approvals/ApprovalsPage.vue') },
  { path: '/time-off/policies', meta: { title: 'timeOff.policies', permission: 'timeoff.manage' }, component: () => import('./timeoff/PoliciesPage.vue') },
  { path: '/file-categories', meta: { title: 'files.categoriesTitle', permission: 'files.manage' }, component: () => import('./files/FileCategoriesPage.vue') },
  { path: '/lists', meta: { title: 'lists.title', permission: 'lists.manage' }, component: () => import('./admin/ListsPage.vue') },
  { path: '/custom-fields', meta: { title: 'customFields.title', administrators: true }, component: () => import('./admin/CustomFieldsPage.vue') },
  { path: '/roles', meta: { title: 'roles.title', administrators: true }, component: () => import('./admin/RolesPage.vue') },
  { path: '/records', meta: { title: 'records.title', administrators: true }, component: () => import('./records/RecordsPage.vue') },
  { path: '/log', meta: { title: 'log.title', permission: 'log.view' }, component: () => import('./log/LogPage.vue') },
]

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    ...navigation,
    { path: '/reviews/:round(\\d+)/:employee(\\d+)', meta: { title: 'reviews.title' }, component: () => import('./reviews/ReadPage.vue') },
    { path: '/reviews/:round(\\d+)/:employee(\\d+)/:kind(self|manager|note)', meta: { title: 'reviews.title' }, component: () => import('./reviews/WritePage.vue') },
    { path: '/records/rules', meta: { title: 'records.rules' }, component: () => import('./records/RulesPage.vue') },
    { path: '/records/holds', meta: { title: 'holds.title' }, component: () => import('./records/HoldsPage.vue') },
    { path: '/records/deleted', meta: { title: 'deleted.title' }, component: () => import('./records/DeletedPage.vue') },
    { path: '/records/people/:id(\\d+)', meta: { title: 'records.title' }, component: () => import('./records/PersonPage.vue') },
    { path: '/people/import', meta: { title: 'imports.title' }, component: () => import('./imports/ImportStart.vue') },
    { path: '/people/import/file', meta: { title: 'imports.title' }, component: () => import('./imports/ImportPage.vue') },
    { path: '/people/import/bamboohr', meta: { title: 'bamboohr.title' }, component: () => import('./imports/PartsPage.vue') },
    { path: '/people/import/bamboohr/people', meta: { title: 'bamboohr.title' }, component: () => import('./imports/account/AccountPage.vue') },
    { path: '/people/import/bamboohr/files', meta: { title: 'bamboohr.title' }, component: () => import('./imports/files/FilesPage.vue') },
    { path: '/people/import/bamboohr/time-off', meta: { title: 'bamboohr.title' }, component: () => import('./imports/away/AwayPage.vue') },
    { path: '/notifications', meta: { title: 'notifications.title' }, component: () => import('./notifications/NotificationsPage.vue') },
    { path: '/account', meta: { title: 'account.title' }, component: () => import('./pages/AccountPage.vue') },
    { path: '/sign-in', meta: { title: 'signIn.title', public: true }, component: SignInPage },
    { path: '/:path(.*)*', meta: { title: 'notFound.title' }, component: NotFoundPage },
  ],
  scrollBehavior: (to, from, saved) => saved ?? (to.path === from.path ? false : { top: 0 }),
})

/** The page to open after signing in: the `to` in the address, if it is one of ours. */
export const afterSignIn = (to: unknown) => (typeof to === 'string' && /^\/(?![/\\])/.test(to) ? to : '/')

router.beforeEach(async (to) => {
  const session = useSessionStore()
  if (session.status === 'unknown') await session.load()
  if (session.status === 'signedOut' && !to.meta.public) return { path: '/sign-in', query: to.fullPath === '/' ? {} : { to: to.fullPath } }
  if (session.status === 'signedIn' && to.path === '/sign-in') return afterSignIn(to.query.to)
})
