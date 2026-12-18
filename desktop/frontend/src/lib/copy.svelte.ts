import { ClipboardSetText } from '@wailsjs/runtime/runtime'
import { fail } from './state.svelte'

// copier copies text and reports copied for two seconds after; call stop on unmount.
export function copier() {
  let copied = $state(false)
  let timer: ReturnType<typeof setTimeout>
  return {
    get copied() { return copied },
    async copy(text: string) {
      try {
        await ClipboardSetText(text)
        copied = true
        clearTimeout(timer)
        timer = setTimeout(() => (copied = false), 2000)
      } catch (e) {
        fail(e)
      }
    },
    stop: () => clearTimeout(timer),
  }
}

// armer asks for a second click: confirm(key) arms key and returns false, then
// true if key is clicked again within ms. Call stop on unmount.
export function armer(ms = 5000) {
  let armed = $state('')
  let timer: ReturnType<typeof setTimeout>
  return {
    get armed() { return armed },
    confirm(key = 'yes'): boolean {
      clearTimeout(timer)
      if (armed === key) {
        armed = ''
        return true
      }
      armed = key
      timer = setTimeout(() => (armed = ''), ms)
      return false
    },
    reset() {
      clearTimeout(timer)
      armed = ''
    },
    stop: () => clearTimeout(timer),
  }
}
