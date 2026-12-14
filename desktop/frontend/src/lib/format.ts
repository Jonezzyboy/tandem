export function ago(iso: string | number, now = Date.now()): string {
  const t = typeof iso === 'number' ? iso : Date.parse(iso)
  if (!t || t < 0) return ''
  const s = Math.max(0, Math.round((now - t) / 1000))
  if (s < 60) return `${s}s`
  const m = Math.round(s / 60)
  if (m < 60) return `${m}m`
  const h = Math.round(m / 60)
  if (h < 48) return `${h}h`
  return `${Math.round(h / 24)}d`
}

export function reviewLabel(review: string): string {
  switch (review) {
    case 'APPROVED':
      return 'Approved'
    case 'CHANGES_REQUESTED':
      return 'Changes requested'
    case 'REVIEW_REQUIRED':
      return 'Awaiting review'
    default:
      return 'No review yet'
  }
}

export function shortRepo(repo: string): string {
  return repo.slice(repo.lastIndexOf('/') + 1)
}

// bareTitle drops a leading "<prefix>:" from title, as PR titles add it back,
// only when prefix stands as a whole word. Keep in sync with core.TrimTitlePrefix.
export function bareTitle(title: string, prefix: string): string {
  const rest = title.slice(prefix.length)
  if (!title.startsWith(prefix) || (rest && !/^[ :]/.test(rest))) return title.trim()
  return rest.replace(/^[ :]+/, '').trim()
}

// slackMessage is the note posted in Slack once a change's PRs are open: the
// ticket and title, then each repo's PR in merge order.

export function slackMessage(key: string, title: string, prs: { repo: string; url: string; level: number }[]): string {
  title = bareTitle(title, key)
  const sorted = prs.filter((p) => p.url).sort((a, b) => a.level - b.level)
  if (!sorted.length) return ''
  const head = `${key}${title ? ` - ${title}` : ''}:`
  if (sorted.length === 1) return `${head} ${sorted[0].url}`
  return [head, ...sorted.map((p) => `• ${shortRepo(p.repo)}: ${p.url}`)].join('\n')
}

// plainLine is a line of terminal output as it last showed: colour codes
// dropped, and only the text after the last carriage return.
export function plainLine(line: string): string {
  return line.slice(line.lastIndexOf('\r') + 1).replace(/\x1b\[[0-9;?]*[A-Za-z]/g, '')
}
