<script lang="ts">
  type Name =
    | 'check' | 'x' | 'clock' | 'running' | 'alert' | 'refresh' | 'sync' | 'play'
    | 'folder' | 'code' | 'external' | 'plus' | 'inbox' | 'branch' | 'send' | 'close' | 'settings' | 'trash' | 'link' | 'copy' | 'search' | 'stack' | 'chevron-down' | 'tick'

  let { name, size = 16, color = 'currentColor', spin = false }: { name: Name; size?: number; color?: string; spin?: boolean } = $props()

  // Anything busy shows the dotted ring spinning.
  const shown = $derived(spin ? 'running' : name)
</script>

<svg class="icon" class:spin width={size} height={size} viewBox="0 0 16 16" fill="none" stroke={color} stroke-width="1.6"
  stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
  {#if shown === 'check'}
    <circle cx="8" cy="8" r="6.5" /><path d="M5 8.2l2 2 4-4.4" />
  {:else if shown === 'x'}
    <circle cx="8" cy="8" r="6.5" /><path d="M5.8 5.8l4.4 4.4M10.2 5.8l-4.4 4.4" />
  {:else if shown === 'clock'}
    <circle cx="8" cy="8" r="6.5" /><path d="M8 4.8V8l2.2 1.6" />
  {:else if shown === 'running'}
    <circle cx="8" cy="8" r="6.5" stroke-dasharray="3 2.4" />
  {:else if shown === 'alert'}
    <circle cx="8" cy="8" r="6.5" /><path d="M8 4.6v4.2M8 11.2v.2" />
  {:else if shown === 'refresh'}
    <path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9" /><path d="M13.5 2.5v3h-3" />
  {:else if shown === 'sync'}
    <path d="M2.5 6.5A5.5 5.5 0 0 1 12.6 4.5M13.5 9.5A5.5 5.5 0 0 1 3.4 11.5" /><path d="M12.8 1.8v2.9H9.9M3.2 14.2v-2.9h2.9" />
  {:else if shown === 'play'}
    <path d="M5 3.5v9l7-4.5z" />
  {:else if shown === 'folder'}
    <path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h2.6l1.5 1.6h4.9A1.5 1.5 0 0 1 14 6.1v5.4a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5z" />
  {:else if shown === 'code'}
    <path d="M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5" />
  {:else if shown === 'external'}
    <path d="M9 2.5h4.5V7M13.5 2.5L7.5 8.5M11.5 9.5v3a1 1 0 0 1-1 1h-7a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1h3" />
  {:else if shown === 'plus'}
    <path d="M8 3v10M3 8h10" />
  {:else if shown === 'inbox'}
    <path d="M2 9l1.8-5.2A1.2 1.2 0 0 1 4.9 3h6.2a1.2 1.2 0 0 1 1.1.8L14 9v3.5a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1z" /><path d="M2 9h3.5l1 1.8h3l1-1.8H14" />
  {:else if shown === 'tick'}
    <path d="M3.5 8.5l3 3 6-7" />
  {:else if shown === 'chevron-down'}
    <path d="M4.5 6.5L8 10l3.5-3.5" />
  {:else if shown === 'stack'}
    <path d="M8 2l6 3-6 3-6-3z" /><path d="M2 8l6 3 6-3" /><path d="M2 11l6 3 6-3" />
  {:else if shown === 'branch'}
    <circle cx="4.5" cy="3.5" r="1.5" /><circle cx="4.5" cy="12.5" r="1.5" /><circle cx="11.5" cy="5" r="1.5" /><path d="M4.5 5v6M11.5 6.5c0 3-7 2-7 4.5" />
  {:else if shown === 'send'}
    <path d="M14 2L7 9M14 2l-4.5 12L7 9 2 6.5z" />
  {:else if shown === 'settings'}
    <circle cx="8" cy="8" r="2.2" /><path d="M8 1.8v1.6M8 12.6v1.6M1.8 8h1.6M12.6 8h1.6M3.6 3.6l1.1 1.1M11.3 11.3l1.1 1.1M3.6 12.4l1.1-1.1M11.3 4.7l1.1-1.1" /><circle cx="8" cy="8" r="4.6" />
  {:else if shown === 'copy'}
    <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" /><path d="M10.5 5.5V3.5a1 1 0 0 0-1-1h-6a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2" />
  {:else if shown === 'link'}
    <path d="M6.8 9.2a2.6 2.6 0 0 0 3.7 0l2.2-2.2a2.6 2.6 0 0 0-3.7-3.7l-.9.9M9.2 6.8a2.6 2.6 0 0 0-3.7 0L3.3 9a2.6 2.6 0 0 0 3.7 3.7l.9-.9" />
  {:else if shown === 'trash'}
    <path d="M2.5 4.5h11M6.5 4.5V3a1 1 0 0 1 1-1h1a1 1 0 0 1 1 1v1.5M4 4.5l.7 8.6a1 1 0 0 0 1 .9h4.6a1 1 0 0 0 1-.9l.7-8.6M6.8 7v4.5M9.2 7v4.5" />
  {:else if shown === 'search'}
    <circle cx="7" cy="7" r="4.5" /><path d="M10.4 10.4L14 14" />
  {:else if shown === 'close'}
    <path d="M4 4l8 8M12 4l-8 8" />
  {/if}
</svg>
