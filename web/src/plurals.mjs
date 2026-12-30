// Integer categories in the same order as internal/mail/text.go.
export function pluralRule(code) {
  const rules = new Intl.PluralRules(code)
  const forms = [...new Set([1, 2, 3, 5, 0, 11, 100].map(n => rules.select(n)))]
  // `available` is how many forms the text has. The last one is for all that it doesn't have.
  function select(n, available = forms.length) {
    const index = forms.indexOf(rules.select(n))
    return Math.min(index < 0 ? forms.length - 1 : index, available - 1)
  }
  return Object.assign(select, { forms })
}
