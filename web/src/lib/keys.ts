const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

/** Shown on the search button: ⌘K on Apple devices, Ctrl K elsewhere. */
export const paletteKey = isMac ? '⌘K' : 'Ctrl K'
export const paletteShortcut = isMac ? 'Meta+K' : 'Control+K'
