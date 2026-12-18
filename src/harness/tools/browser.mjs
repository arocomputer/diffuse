// Runs one isolated reproduction. The operator supplies the origin, never a repository script.
import { pathToFileURL } from 'node:url'
import { readFileSync } from 'node:fs'

const { chromium } = await import(pathToFileURL(process.argv[1]))

const { origin, path, steps } = JSON.parse(readFileSync(0, 'utf8'))
const target = new URL(path, origin)
if (target.origin !== origin || target.username || target.password) process.exit(1)
const browser = await chromium.launch({
  chromiumSandbox: true,
  args: [
    '--disable-background-networking',
    '--disable-features=Prerender2',
    '--host-resolver-rules=MAP * ~NOTFOUND',
    '--force-webrtc-ip-handling-policy=disable_non_proxied_udp',
  ],
})
try {
  const size = { width: 1024, height: 720 }
  const context = await browser.newContext({
    serviceWorkers: 'block', acceptDownloads: false, viewport: size,
    recordVideo: { dir: '.', size },
  })
  context.setDefaultTimeout(2500)
  await context.routeWebSocket('**/*', socket => socket.close())
  let blocked = 0
  await context.route('**/*', async route => {
    const request = route.request()
    if (new URL(request.url()).origin !== origin || !['GET', 'HEAD'].includes(request.method())) {
      blocked++
      return route.abort()
    }
    // Chromium can otherwise follow a redirect without invoking the route again.
    try {
      const response = await route.fetch({ maxRedirects: 0, timeout: 4000 })
      if (response.status() >= 300 && response.status() < 400) {
        blocked++
        return route.abort()
      }
      await route.fulfill({ response })
    } catch {
      await route.abort().catch(() => {})
    }
  })
  const page = await context.newPage()
  context.on('page', popup => popup.close().catch(() => {}))
  const initial = await page.goto(target.href, { waitUntil: 'domcontentloaded', timeout: 6000 })
  const states = []
  const observe = async () => {
    await page.waitForTimeout(350)
    if (new URL(page.url()).origin !== origin) throw new Error('outside review site')
    states.push((await page.locator('body').ariaSnapshot()).slice(0, 1800))
  }
  await observe()
  for (const { action, target, value } of steps) {
    if (action === 'click') await page.getByText(target, { exact: true }).click()
    if (action === 'fill') await page.getByLabel(target, { exact: true }).fill(value)
    if (action === 'wait') await page.getByText(target, { exact: true }).waitFor({ state: 'visible' })
    await observe()
  }
  await page.waitForTimeout(850)
  const video = page.video()
  await context.close()
  await video.saveAs('result.webm')
  process.stdout.write(JSON.stringify({ status: initial?.status(), states, blocked }))
} finally {
  await browser.close()
}
