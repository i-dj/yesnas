/** Large capacity figure: the integer stands out, the decimals and unit are smaller and dimmer */
export function Amount({ text }: { text: string }) {
  const [, int, rest] = /^(\d+)(.*)$/.exec(text) ?? ['', text, '']
  return (
    <>
      {int}
      {rest && <span className="font-sans text-[0.55em] font-normal tracking-normal opacity-60">{rest}</span>}
    </>
  )
}
