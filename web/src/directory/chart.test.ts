import { expect, it } from 'vitest'
import { above, chartOf, type Person } from './chart'

const person = (id: string, managerId: string | null): Person => ({ id, name: id, managerId, profile: false, values: {} })

it('puts people below their managers, and at the top without one that is known', () => {
  const chart = chartOf([person('rosa', null), person('mei', 'rosa'), person('noa', 'mei'), person('jonas', 'gone')])
  expect(chart.top.map((p) => p.id)).toEqual(['rosa', 'jonas'])
  expect(chart.reports.get('mei')!.map((p) => p.id)).toEqual(['noa'])
  expect(above(chart, 'noa')).toEqual(['mei', 'rosa'])
})

it('loses nobody in a circle', () => {
  const people = [person('a', 'c'), person('b', 'a'), person('c', 'b'), person('d', 'c'), person('self', 'self')]
  const chart = chartOf(people)
  const seen: string[] = []
  const visit = (p: Person) => {
    seen.push(p.id)
    chart.reports.get(p.id)?.forEach(visit)
  }
  chart.top.forEach(visit)
  expect(seen.sort()).toEqual(['a', 'b', 'c', 'd', 'self'])
  expect(above(chart, 'd')).toEqual(['c', 'b', 'a'])
})
