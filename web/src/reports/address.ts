import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'

/** Choices of a report that are in the address, so a link and Back keep them. */
export function useAddress() {
  const route = useRoute()
  const router = useRouter()
  const text = (name: string) => (typeof route.query[name] === 'string' ? route.query[name] : '')
  const go = (change: Record<string, string>) =>
    router.push({ path: '/reports', query: Object.fromEntries(Object.entries({ ...route.query, ...change }).filter(([, value]) => value)) as Record<string, string> })
  const choice = (name: string) => computed({ get: () => text(name), set: (value: string) => void go({ [name]: value }) })
  return { text, go, choice }
}
