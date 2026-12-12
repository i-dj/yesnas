/** Join className values, ignoring falsy ones */
export const cn = (...parts: (string | false | null | undefined)[]) => parts.filter(Boolean).join(' ')
