/** Save content as a file and download it to this device */
export function saveFile(blob: Blob, name: string) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = name
  a.click()
  // if released at once, Safari can't find the content before the download starts
  setTimeout(() => URL.revokeObjectURL(a.href), 10_000)
}
