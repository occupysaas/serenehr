import { onScopeDispose } from 'vue'

const checks = new Set<() => boolean>()
const keeps = new Set<() => boolean>()

const add = (to: Set<() => boolean>, check: () => boolean) => {
  to.add(check)
  onScopeDispose(() => to.delete(check))
}

/** Asks before the page is left while `check` says there are unsaved changes. */
export const useUnsaved = (check: () => boolean) => add(checks, check)
export const hasUnsaved = () => [...checks].some((check) => check())

/** Keeps the page when the session ends while `check` says so. The page itself asks the person to
 * sign in again, and looks with the session's `check` whether they did. */
export const keepPage = (check: () => boolean) => add(keeps, check)
export const keepsPage = () => [...keeps].some((check) => check())
