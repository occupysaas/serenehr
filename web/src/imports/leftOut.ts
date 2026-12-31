import type { Schemas } from '../api/client'

type Person = Schemas['ImportPerson']
type Problem = Schemas['ImportProblem']

/** Keeps a spreadsheet from running a cell, like `harmless` in internal/reports. An import takes the marks off again. */
function harmless(text: string) {
  const start = /^(?:[\t\r\n]|[\s"]*[=+\-@＝＋－＠])/.test(text) ? "'" : ''
  return start + text.replace(/([,;\t\r\n][\s"]*)([=+\-@＝＋－＠])/g, "$1'$2")
}
const cell = (text: string) => (/[",;\t\r\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text)

/** The lines of those who were left out, with the reasons in a last column. The server doesn't keep the file, so it is made here. */
export function leftOutFile(header: string[], people: Person[], reason: (problem: Problem) => string) {
  const lines = people.filter((p) => p.cells).map((p) => [...p.cells!, p.problems.map(reason).join(' ')])
  const text = [header, ...lines].map((line) => `${line.map((c) => cell(harmless(c))).join(',')}\r\n`).join('')
  return new Blob(['\ufeff', text], { type: 'text/csv;charset=utf-8' })
}
