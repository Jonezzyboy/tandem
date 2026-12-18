import { test } from 'node:test'
import assert from 'node:assert/strict'
import { continueList, htmlToMarkdown, renderMarkdown } from './markdown.ts'

// The preview is shown with {@html} in a page that can call the app's Go methods.
test('renderMarkdown shows raw HTML and unsafe links as text', () => {
  const html = renderMarkdown(
    [
      '<script>alert(1)</script>',
      'hi <img src=x onerror="alert(1)"> there',
      '<a href="javascript:alert(1)">a</a>',
      '[click](javascript:alert(1))',
      '![pic](https://example.com/x.png" onerror="alert(1))',
    ].join('\n\n'),
  )
  assert.doesNotMatch(html, /<(script|img|iframe)\b/i)
  assert.doesNotMatch(html, /<a\b[^>]*javascript:/i)
  assert.doesNotMatch(html, /<[^>]*\son\w+=/i)
})

test('renderMarkdown shows links the app cannot open as text', () => {
  assert.equal(renderMarkdown('[a](http://example.com) [b](mailto:x@example.com)'), '<p>a b</p>\n')
})

test('renderMarkdown keeps safe links and formatting', () => {
  assert.equal(renderMarkdown('**b** [x](https://example.com)'), '<p><strong>b</strong> <a href="https://example.com">x</a></p>\n')
})

test('renderMarkdown shows an uppercase scheme as text, as OpenURL refuses it', () => {
  assert.equal(renderMarkdown('[a](HTTPS://example.com)'), '<p>a</p>\n')
})

test('continueList carries a list on, and an empty item ends it', () => {
  assert.deepEqual(continueList('- item'), { insert: '\n- ' })
  assert.deepEqual(continueList('  9. item'), { insert: '\n  10. ' })
  assert.deepEqual(continueList('3) item'), { insert: '\n4) ' })
  assert.deepEqual(continueList('- [x] done'), { insert: '\n- [ ] ' })
  assert.deepEqual(continueList('- '), { end: 2 })
  assert.deepEqual(continueList('1. [ ] '), { end: 7 })
  assert.equal(continueList('plain text'), null)
})

// Just enough of a DOM element for htmlToMarkdown: node --test has no DOMParser.
type Fake = {
  nodeType: number
  tagName?: string
  id: string
  textContent: string
  style: Record<string, string>
  childNodes: Fake[]
  children: Fake[]
  getAttribute: (name: string) => string | null
  querySelectorAll: (tag: string) => Fake[]
}
const txt = (s: string): Fake => ({ nodeType: 3, id: '', textContent: s, style: {}, childNodes: [], children: [], getAttribute: () => null, querySelectorAll: () => [] })
function h(tag: string, attrs: Record<string, string>, ...kids: (Fake | string)[]): Fake {
  const childNodes = kids.map((k) => (typeof k === 'string' ? txt(k) : k))
  const el: Fake = {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    id: attrs.id ?? '',
    style: { fontWeight: attrs.fontWeight ?? '', fontStyle: '' },
    childNodes,
    children: childNodes.filter((c) => c.nodeType === 1),
    textContent: childNodes.map((c) => c.textContent).join(''),
    getAttribute: (name) => attrs[name] ?? null,
    querySelectorAll: (t) => childNodes.flatMap((c) => [...(c.tagName === t.toUpperCase() ? [c] : []), ...c.querySelectorAll(t)]),
  }
  return el
}
const convert = (root: Fake) => htmlToMarkdown('<ul>', () => root as unknown as Node)

test('htmlToMarkdown turns a Google Docs paste into a tight nested list', () => {
  const doc = h('body', {},
    h('b', { id: 'docs-internal-guid-1', fontWeight: 'normal' },
      h('ul', {}, h('li', { 'aria-level': '1' }, h('p', {}, 'Login'))),
      h('ul', {}, h('li', { 'aria-level': '2' }, h('p', {}, 'With ', h('span', { fontWeight: '700' }, 'SSO')))),
      h('ul', {}, h('li', { 'aria-level': '1' }, h('p', {}, 'Logout')))))
  assert.equal(convert(doc), '- Login\n  - With **SSO**\n- Logout')
})

test('htmlToMarkdown escapes pipes in tables and drops unsafe links', () => {
  const doc = h('body', {},
    h('table', {},
      h('tr', {}, h('th', {}, 'Flag'), h('th', {}, 'Values')),
      h('tr', {}, h('td', {}, 'mode'), h('td', {}, 'a|b'))),
    h('p', {}, h('a', { href: 'javascript:alert(1)' }, 'click'), ' and ', h('a', { href: 'https://example.com' }, 'docs')))
  assert.equal(convert(doc), '| Flag | Values |\n| --- | --- |\n| mode | a\\|b |\n\nclick and [docs](https://example.com)')
})

test('htmlToMarkdown leaves plain pastes to the browser', () => {
  assert.equal(htmlToMarkdown('<div><span>code</span></div>', () => { throw new Error('parsed') }), null)
})
