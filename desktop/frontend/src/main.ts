import { mount } from 'svelte'
import '@fontsource-variable/geist'
import '@fontsource-variable/geist-mono'
import '@fontsource-variable/bricolage-grotesque'
import './themes.css'
import './app.css'
import App from './App.svelte'

// Single-line fields hold repo, branch and ticket names that macOS would "correct".
document.addEventListener('focusin', (e) => {
  if (!(e.target instanceof HTMLInputElement)) return
  e.target.setAttribute('autocorrect', 'off')
  e.target.setAttribute('spellcheck', 'false')
  e.target.setAttribute('writingsuggestions', 'false')
})

mount(App, { target: document.getElementById('app')! })
