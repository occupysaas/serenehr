export function pluralRule(code: string): ((n: number, available?: number) => number) & { forms: string[] }
