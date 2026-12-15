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
