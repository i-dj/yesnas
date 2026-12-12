import { createStore } from './store'

export const paletteOpen = createStore(false)
export const openPalette = () => paletteOpen.set(true)
