import { test } from 'node:test'
import assert from 'node:assert/strict'
import { continueList, renderMarkdown } from './markdown.ts'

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
