const usageForm = document.getElementById("windowsUsageForm")
const usageMode = document.getElementById("windowsUsageMode")
const usageDate = document.getElementById("windowsUsageDate")
const usageStart = document.getElementById("windowsUsageStart")
const usageEnd = document.getElementById("windowsUsageEnd")
const usageSubmit = document.getElementById("windowsUsageSubmit")
const usageStatus = document.getElementById("windowsUsageStatus")
const usagePeriod = document.getElementById("windowsUsagePeriod")
const usageTotals = ["Total", "Download", "Upload"].map((label) => document.getElementById(`windowsUsage${label}`))
const usageAppSource = document.getElementById("windowsUsageAppSource")
const usageAppSearch = document.getElementById("windowsUsageAppSearch")
const usageAppSourceNote = document.getElementById("windowsUsageAppSourceNote")
const usageAppStatus = document.getElementById("windowsUsageAppStatus")
const usageAppTable = document.getElementById("windowsUsageAppTable")
const usageAppRows = document.getElementById("windowsUsageAppRows")
const usageEstimates = document.getElementById("windowsUsageEstimates")
const usageEstimateRows = document.getElementById("windowsUsageEstimateRows")
const usageEstimateError = document.getElementById("windowsUsageEstimateError")
const runtimeDownload = document.getElementById("codexRuntimeDownload")
const runtimeUpload = document.getElementById("codexRuntimeUpload")
const runtimeStatus = document.getElementById("codexRuntimeStatus")
const runtimeTable = document.getElementById("codexRuntimeTable")
const runtimeRows = document.getElementById("codexRuntimeRows")
const usageAppData = { windows: null, ledger: null }

const localMinute = (date) => new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
const localTimeLabel = (timestamp) => localMinute(new Date(timestamp)).replace("T", " ")

function selectedWindowsRange() {
  if (usageMode.value === "custom") {
    return [new Date(usageStart.value).getTime(), new Date(usageEnd.value).getTime()]
  }
  const day = new Date(`${usageDate.value}T00:00:00`)
  const start = day.getTime()
  day.setDate(day.getDate() + 1)
  return [start, day.getTime()]
}

function windowsUsageBytes(bytes) {
  const units = ["B", "KB", "MB", "GB", "TB", "PB"]
  let unit = 0
  while (bytes >= 1000 && unit < units.length - 1) {
    bytes /= 1000
    unit++
  }
  return `${bytes.toLocaleString("zh-CN", { maximumFractionDigits: 2, minimumFractionDigits: unit ? 2 : 0 })} ${units[unit]}`
}

function renderUsageApps() {
  const windows = usageAppSource.value === "windows"
  usageAppSourceNote.textContent = windows
    ? "按 Windows 归属统计。经 Clash 中转的流量通常记在 Clash 内核名下。"
    : "按 Clash 连接的原始软件统计，包含代理和直连，从账本开始采集时算起。"
  const result = usageAppData[usageAppSource.value]
  const search = usageAppSearch.value.trim().toLowerCase()
  const rows = (result?.apps || []).filter((app) => app.name.toLowerCase().includes(search))
  usageAppRows.replaceChildren(...rows.map((app) => {
    const row = document.createElement("tr")
    const label = document.createElement("th")
    label.scope = "row"
    label.textContent = app.name
    row.append(label)
    for (const bytes of [app.download, app.upload]) {
      const cell = row.insertCell()
      cell.textContent = windowsUsageBytes(bytes)
    }
    return row
  }))
  usageAppTable.hidden = !rows.length
  usageAppStatus.textContent = result?.error || (result?.apps.length && !rows.length ? "没有匹配的软件。" : result?.message || "")
  usageAppStatus.hidden = !usageAppStatus.textContent
}

async function usageJSON(path, query) {
  const response = await fetch(`${path}?${new URLSearchParams(query)}`, { signal: AbortSignal.timeout(23000) })
  if (!response.ok) throw new Error("usage query failed")
  return response.json()
}

async function readUsageWindows(start, end) {
  try {
    const localHost = ["localhost", "127.0.0.1", "[::1]"].includes(location.hostname)
    const usage = await usageJSON("/api/windows/usage", localHost ? { start, end, apps: 1 } : { start, end })
    const apps = (usage.apps || []).map((app) => ({ ...app, name: app.name || "未归属的软件或系统流量" }))
    usageAppData.windows = {
      apps,
      message: localHost ? (apps.length ? "" : "该时段没有查到 Windows 软件用量。") : "请在账本所在的电脑上打开此页面，查看 Windows 软件用量。",
    }
    usagePeriod.textContent = `${localTimeLabel(usage.start)} 至 ${localTimeLabel(usage.end)}（本机时间）`
    usagePeriod.hidden = false
    if (usage.matchedProfiles) {
      const values = [usage.upload + usage.download, usage.download, usage.upload]
      usageTotals.forEach((element, index) => { element.textContent = windowsUsageBytes(values[index]) })
    }
    const missing = usage.matchedProfiles ? "" : "该时段没有查到 Windows 归属给 Clash 内核的记录。"
    usageStatus.textContent = usage.failedProfiles
      ? `${missing}有 ${usage.failedProfiles} 个网络配置查询失败，数据可能不完整。`
      : missing
  } catch {
    usageAppData.windows = { apps: [], error: "暂时无法读取 Windows 软件用量。" }
    usageStatus.textContent = "暂时无法读取 Windows 历史用量。"
  }
  renderUsageApps()
}

async function readUsageLedger(start, end) {
  try {
    // The aggregate API accepts an inclusive end. The form uses an exclusive end.
    const rows = await usageJSON("/api/traffic/aggregate", { start, end: end - 1, dimension: "process" })
    const apps = (rows || []).map((row) => ({ name: row.label, upload: row.upload, download: row.download }))
    apps.sort((left, right) => right.download - left.download || left.name.localeCompare(right.name))
    usageAppData.ledger = { apps, message: apps.length ? "" : "该时段没有已采集的软件连接用量。" }
  } catch {
    usageAppData.ledger = { apps: [], error: "暂时无法读取 Clash 连接账本。" }
  }
  renderUsageApps()
}

async function readUsageEstimates(start, end) {
  if (!["localhost", "127.0.0.1", "[::1]"].includes(location.hostname)) return
  try {
    const estimates = await usageJSON("/api/windows/usage-estimates", { start, end })
    usageEstimateRows.replaceChildren(...estimates.map((estimate) => {
      const item = document.createElement("li")
      const title = document.createElement("strong")
      title.textContent = `${estimate.label} · 下载 ${windowsUsageBytes(estimate.download)}`
      const period = document.createElement("p")
      period.textContent = `${localTimeLabel(estimate.start)} 至 ${localTimeLabel(estimate.end)}（本机时间）`
      item.append(title, period)
      if (estimate.note) {
        const note = document.createElement("p")
        note.textContent = estimate.note
        item.append(note)
      }
      return item
    }))
    usageEstimates.hidden = !estimates.length
  } catch {
    usageEstimateError.hidden = false
  }
}

async function readCodexRuntimeUsage(start, end) {
  try {
    const { runtime, apps } = await usageJSON("/api/traffic/codex-runtime", { start, end })
    if (!apps.length) {
      runtimeStatus.textContent = "该时段没有账本已采集的 Codex 连接用量。"
      return
    }
    runtimeDownload.textContent = windowsUsageBytes(runtime.download)
    runtimeUpload.textContent = windowsUsageBytes(runtime.upload)
    runtimeRows.replaceChildren(...apps.flatMap((app) => [
      ["Runtime 域名", app.runtime],
      ["其他连接", app.other],
    ].map(([category, bytes]) => {
      const row = document.createElement("tr")
      const label = document.createElement("th")
      label.scope = "row"
      label.textContent = app.process
      row.append(label)
      for (const value of [category, windowsUsageBytes(bytes.download), windowsUsageBytes(bytes.upload)]) {
        row.insertCell().textContent = value
      }
      return row
    })))
    runtimeTable.hidden = false
    runtimeStatus.textContent = runtime.download || runtime.upload ? "" : "该时段有 Codex 连接，未采集到 Runtime 域名用量。"
  } catch {
    runtimeStatus.textContent = "暂时无法读取 Codex Runtime 连接用量。"
  }
}

async function loadWindowsUsage() {
  const [start, requestedEnd] = selectedWindowsRange()
  const now = Date.now()
  const end = Math.min(requestedEnd, now)
  usagePeriod.hidden = true
  usageEstimates.hidden = true
  usageEstimateError.hidden = true
  runtimeTable.hidden = true
  runtimeDownload.textContent = runtimeUpload.textContent = "—"
  runtimeStatus.textContent = ""
  usageTotals.forEach((element) => { element.textContent = "—" })
  usageAppData.windows = usageAppData.ledger = null
  renderUsageApps()
  if (!Number.isFinite(start) || !Number.isFinite(requestedEnd) || start >= end || requestedEnd - start > 31 * 86400000) {
    usageStatus.textContent = "请选择有效的时间范围，最长 31 天。"
    return
  }
  usageSubmit.disabled = true
  usageStatus.textContent = "正在读取 Windows 用量记录…"
  runtimeStatus.textContent = "正在读取 Codex 连接用量…"
  await Promise.all([
    readUsageWindows(start, end), readUsageLedger(start, end), readUsageEstimates(start, end), readCodexRuntimeUsage(start, end),
  ])
  usageSubmit.disabled = false
}

const usageNow = new Date()
const previousDay = new Date(usageNow)
previousDay.setDate(previousDay.getDate() - 1)
usageDate.value = localMinute(previousDay).slice(0, 10)
usageDate.max = localMinute(usageNow).slice(0, 10)
usageStart.value = `${usageDate.value}T00:00`
usageEnd.value = `${usageDate.max}T00:00`

usageMode.addEventListener("change", () => {
  const custom = usageMode.value === "custom"
  document.getElementById("windowsUsageDayFields").hidden = custom
  document.getElementById("windowsUsageCustomFields").hidden = !custom
  usageDate.disabled = custom
  usageStart.disabled = usageEnd.disabled = !custom
})
usageForm.addEventListener("submit", (event) => {
  event.preventDefault()
  if (!usageSubmit.disabled) loadWindowsUsage()
})
usageAppSource.addEventListener("change", renderUsageApps)
usageAppSearch.addEventListener("input", renderUsageApps)
loadWindowsUsage()
