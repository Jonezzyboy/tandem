<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, buttonLabel, title, triggerClass = 'btn', align = 'end', up = false, disabled = false, trigger, children }: {
    label: string
    buttonLabel?: string
    title?: string
    triggerClass?: string
    align?: 'start' | 'end'
    up?: boolean
    disabled?: boolean
    trigger: Snippet
    children: Snippet<[close: () => void]>
  } = $props()

  let open = $state(false)
  let root: HTMLElement
  let button: HTMLButtonElement
  let menu = $state<HTMLElement>()

  const items = () => [...(menu?.querySelectorAll<HTMLElement>('[role="menuitem"]:not(:disabled)') ?? [])]

  function close(refocus = true) {
    open = false
    if (refocus) button.focus()
  }

  $effect(() => {
    if (open && menu) items()[0]?.focus()
  })

  function onkeydown(e: KeyboardEvent) {
    const list = items()
    const i = list.indexOf(document.activeElement as HTMLElement)
    const move = (to: number) => {
      e.preventDefault()
      list[(to + list.length) % list.length]?.focus()
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      // Keeps App's window-level Escape handling from also acting on it.
      e.stopPropagation()
      close()
    } else if (e.key === 'ArrowDown') move(i + 1)
    else if (e.key === 'ArrowUp') move(i - 1)
    else if (e.key === 'Home') move(0)
    else if (e.key === 'End') move(-1)
    else if (e.key === 'Tab') close(false)
  }

  function triggerKey(e: KeyboardEvent) {
    if (e.key === 'ArrowDown' && !open) {
      e.preventDefault()
      open = true
    }
  }

  function outside(e: PointerEvent) {
    if (open && !root.contains(e.target as Node)) close(false)
  }
</script>

<svelte:window onpointerdown={outside} />

<div class="menu-root" bind:this={root}>
  <button bind:this={button} class={triggerClass} {disabled} aria-haspopup="menu" aria-expanded={open} aria-label={buttonLabel} {title}
    onclick={() => (open = !open)} onkeydown={triggerKey}>{@render trigger()}</button>
  {#if open}
    <!-- svelte-ignore a11y_interactive_supports_focus -->
    <div class="menu {align}" class:up role="menu" aria-label={label} bind:this={menu} {onkeydown}>
      {@render children(close)}
    </div>
  {/if}
</div>

<style>
  .menu-root { position: relative; display: inline-flex; }
  .menu {
    position: absolute; top: calc(100% + 6px); z-index: 30; min-width: 260px; max-height: calc(100vh - 120px); overflow: auto;
    display: flex; flex-direction: column; gap: 2px; padding: 6px; border: 1px solid var(--line-2); border-radius: 12px;
    background: var(--raised); box-shadow: 0 18px 40px var(--shadow); font-size: 14px; font-weight: 400;
    transform-origin: top right;
    transition: opacity 150ms var(--ease-out), scale 150ms var(--ease-out);
    @starting-style { opacity: 0; scale: 0.96; }
  }
  .menu.end { right: 0; }
  .menu.start { left: 0; transform-origin: top left; }
  .menu.up { top: auto; bottom: calc(100% + 6px); transform-origin: bottom right; }
  .menu.up.start { transform-origin: bottom left; }
  @media (prefers-reduced-motion: reduce) {
    .menu { transition: opacity 150ms var(--ease-out); }
  }
  .menu :global([role='group']) { display: flex; flex-direction: column; }
  .menu :global([role='menuitem']) {
    display: flex; align-items: center; gap: 10px; min-height: 34px; padding: 0 10px; border: 0; border-radius: 7px;
    background: transparent; color: var(--text); text-align: left; cursor: pointer; white-space: nowrap; flex-shrink: 0;
  }
  .menu :global([role='menuitem']:hover:not(:disabled)), .menu :global([role='menuitem']:focus-visible) { background: var(--hover); outline: none; }
  .menu :global([role='menuitem']:disabled) { opacity: 0.45; cursor: default; }
  .menu :global([role='menuitem'] > .label) { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .menu :global(.hint) { font-size: 12px; color: var(--muted); }
  .menu :global(.keys) { margin-left: auto; padding-left: 16px; font: 400 13px/1 -apple-system, system-ui, sans-serif; letter-spacing: 0.08em; color: var(--muted); }
  .menu :global(.menu-heading) { padding: 6px 10px 4px; }
  .menu :global([role='separator']) { height: 1px; margin: 6px 4px; background: var(--line-2); flex-shrink: 0; }
  .menu :global(.danger-item) { color: var(--warn-text); }
</style>
