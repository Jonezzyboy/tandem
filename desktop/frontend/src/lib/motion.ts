import { quintOut } from 'svelte/easing'

// For Svelte's local transitions, which skip a page's first render, so opening a view stays instant.
export const still = matchMedia('(prefers-reduced-motion: reduce)').matches

export const enter = (delay = 0) => ({ y: still ? 0 : 4, duration: 150, delay, easing: quintOut })
export const leave = (y = 4) => ({ y: still ? 0 : y, duration: 150, easing: quintOut })
export const pop = (delay = 0) => ({ start: still ? 1 : 0.85, duration: 200, delay, easing: quintOut })
