// The text of a PDF, read in the browser. links: also the addresses behind its links, which the text often doesn't show.
export async function pdfText(f: File, links = false) {
  const pdfjs = await import('pdfjs-dist') // loaded only when a PDF is attached (it's large)
  pdfjs.GlobalWorkerOptions.workerSrc = (await import('pdfjs-dist/build/pdf.worker.min.mjs?url')).default
  const doc = await pdfjs.getDocument({ data: await f.arrayBuffer() }).promise
  const pages: string[] = []
  const urls = new Set<string>()
  for (let i = 1; i <= doc.numPages; i++) {
    const page = await doc.getPage(i)
    const items = (await page.getTextContent()).items
    pages.push(items.map((it) => ('str' in it ? it.str + (it.hasEOL ? '\n' : '') : '')).join(''))
    if (links) for (const a of await page.getAnnotations()) if (a.url) urls.add(a.url)
  }
  const text = pages.join('\n\n').trim()
  if (!text) throw new Error(`${f.name} has no text to read (a scanned PDF?)`)
  return urls.size ? `${text}\n\nLinks in the PDF: ${[...urls].join(' , ')}` : text
}
