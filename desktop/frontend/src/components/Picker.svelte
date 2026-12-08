<script lang="ts">
  import Icon from './Icon.svelte'
  import Menu from './Menu.svelte'

  type Option = { value: string; label: string }
  let { value = $bindable(''), options, placeholder, label, empty = 'Nothing to pick', mono = true, align = 'start', up = false, disabled = false, onchange }: {
    value?: string
    options: Option[]
    placeholder: string
    label: string
    empty?: string
    mono?: boolean
    align?: 'start' | 'end'
    up?: boolean
    disabled?: boolean
    onchange?: (value: string) => void
  } = $props()

  const current = $derived(options.find((o) => o.value === value))
</script>

<Menu {label} buttonLabel="{label}: {current?.label ?? 'none'}" triggerClass="input picker-trigger" {align} {up} {disabled}>
  {#snippet trigger()}
    <span class="picker-value" class:mono class:placeholder={!current}>{current?.label ?? placeholder}</span>
    <span class="picker-caret"><Icon name="chevron-down" size={14} /></span>
  {/snippet}
  {#snippet children(close)}
    {#each options as o (o.value)}
      <button role="menuitem" aria-current={o.value === value ? 'true' : undefined} onclick={() => { value = o.value; close(); onchange?.(o.value) }}>
        <span class="label" class:mono>{o.label}</span>
        {#if o.value === value}<Icon name="tick" size={14} />{/if}
      </button>
    {:else}
      <div class="picker-empty muted">{empty}</div>
    {/each}
  {/snippet}
</Menu>

<style>
  :global(.picker-trigger) {
    display: flex; align-items: center; gap: 8px; width: 200px; cursor: pointer; text-align: left;
    transition: border-color 120ms ease;
  }
  :global(.picker-trigger:disabled) { cursor: default; opacity: 0.55; }
  :global(.picker-trigger:hover:not(:disabled)) { border-color: var(--muted); }
  :global(.picker-trigger[aria-expanded='true']) { border-color: var(--accent); }
  .picker-value { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; }
  .placeholder { color: var(--muted); font-family: var(--sans); }
  .picker-caret { display: inline-flex; color: var(--muted); }
  .picker-empty { padding: 8px 10px; font-size: 13px; }
</style>
