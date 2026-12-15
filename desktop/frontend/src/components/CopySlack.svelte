<script lang="ts">
  import { onDestroy } from 'svelte'
  import { copier } from '@lib/copy.svelte'
  import Icon from './Icon.svelte'

  let { text, primary = false }: { text: string; primary?: boolean } = $props()

  const clip = copier()
  onDestroy(clip.stop)
</script>

<button class="btn" class:primary onclick={() => clip.copy(text)} title={text}>
  <Icon name={clip.copied ? 'check' : 'link'} />{clip.copied ? 'Copied' : 'Copy for Slack'}
</button>
