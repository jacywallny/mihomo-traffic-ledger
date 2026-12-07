const proxyView = {
  range: document.getElementById("proxyRange"),
  customForm: document.getElementById("proxyCustomRange"),
  start: document.getElementById("proxyStart"),
  end: document.getElementById("proxyEnd"),
  rangeError: document.getElementById("proxyRangeError"),
  grouping: document.getElementById("proxyGrouping"),
  columns: document.getElementById("proxyColumns"),
  processFilter: document.getElementById("proxyProcessFilter"),
  processLabel: document.getElementById("proxySelectedProcess"),
  clearProcess: document.getElementById("proxyClearProcess"),
  search: document.getElementById("proxySearch"),
  list: document.getElementById("proxyRows"),
  empty: document.getElementById("proxyEmpty"),
  count: document.getElementById("proxyCount"),
  more: document.getElementById("proxyMore"),
  rows: [],
  limit: 25,
  customRange: null,
  selectedProcess: null,
}

function proxyTimeRange() {
  const now = new Date()
  const range = proxyView.range.value
  if (range === "custom" && proxyView.customRange) return proxyView.customRange
  const duration = { hour: 3600000, week: 604800000 }[range] ?? 86400000
  const start = range === "today" ? new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
    : now.getTime() - duration
  return { start, end: now.getTime() }
}

function proxyCustomTimeRange() {
  const start = new Date(proxyView.start.value).getTime()
  const end = new Date(proxyView.end.value).getTime()
  if (!Number.isFinite(start) || !Number.isFinite(end) || start <= 0 || end < start) return null
  return { start, end: end + 59999 }
}

async function loadProxyDestinations(start, end, isCurrent) {
  let rows
  try {
    rows = await fetchJSON("/api/traffic/proxy-destinations", { start, end })
  } catch (error) {
    if (isCurrent()) {
      renderProxyDestinations([])
      for (const id of ["proxyTotal", "proxyDownload", "proxyUpload"]) document.getElementById(id).textContent = "—"
      proxyView.empty.textContent = "暂时无法读取代理用量"
    }
    throw error
  }
  if (isCurrent()) renderProxyDestinations(rows)
}

function destinationIdentity(row) {
  return JSON.stringify([row.process, row.outbound, row.target])
}

function proxyRuleMarkup(detail) {
  const rule = [detail.rule, detail.payload].filter(Boolean).join(" · ") || "未记录"
  // Mihomo reports the outbound first, with selection groups following it.
  const chain = [...(detail.chains || [])].reverse().join(" → ") || "未记录"
  return `<div class="proxy-rule">
    <dl>
      <div><dt>命中规则</dt><dd>${escapeHTML(rule)}</dd></div>
      <div><dt>完整代理链</dt><dd>${escapeHTML(chain)}</dd></div>
    </dl>
    <div class="proxy-rule-bytes">上传 ${formatBytes(detail.upload)} · 下载 ${formatBytes(detail.download)}</div>
  </div>`
}

function proxySoftwareTotals(rows) {
  const apps = new Map()
  for (const row of rows) {
    let app = apps.get(row.process)
    if (!app) {
      app = { process: row.process, upload: 0, download: 0 }
      apps.set(row.process, app)
    }
    app.upload += row.upload
    app.download += row.download
  }
  return [...apps.values()].sort((a, b) =>
    (b.upload + b.download) - (a.upload + a.download) || a.process.localeCompare(b.process),
  )
}

function proxyUsageMarkup(used, total) {
  const percent = total ? used * 100 / total : 0
  const share = percent > 0 && percent < 0.1 ? "&lt;0.1%" : `${percent.toFixed(1)}%`
  return `<span class="proxy-usage">
    <span><strong>${formatBytes(used)}</strong> <small>${share}</small></span>
    <i aria-hidden="true" style="--share:${percent}%"></i>
  </span>`
}

function proxySoftwareMarkup(row, total) {
  return `<button class="proxy-software-row" type="button" data-proxy-process="${escapeHTML(row.process)}">
    <span><strong class="proxy-app">${escapeHTML(row.process || "未知软件")}</strong>
      <small>上传 ${formatBytes(row.upload)} · 下载 ${formatBytes(row.download)}</small>
    </span>
    ${proxyUsageMarkup(row.upload + row.download, total)}
  </button>`
}

function renderProxyDestinations(rows = proxyView.rows) {
  proxyView.rows = rows
  const [upload, download] = rows.reduce(([up, down], row) => [up + row.upload, down + row.download], [0, 0])
  const total = upload + download
  document.getElementById("proxyTotal").textContent = formatBytes(total)
  document.getElementById("proxyDownload").textContent = formatBytes(download)
  document.getElementById("proxyUpload").textContent = formatBytes(upload)

  const opened = new Set(Array.from(proxyView.list.querySelectorAll("details[open]"), (row) => row.dataset.route))
  const search = proxyView.search.value.trim().toLowerCase()
  const matches = rows.filter((row) =>
    (proxyView.selectedProcess === null || row.process === proxyView.selectedProcess)
      && [row.process, row.outbound, row.target].some((field) => field.toLowerCase().includes(search)),
  )
  const bySoftware = proxyView.grouping.value === "process"
  const visibleRows = bySoftware ? proxySoftwareTotals(matches) : matches
  proxyView.columns.hidden = bySoftware
  proxyView.processFilter.hidden = proxyView.selectedProcess === null
  proxyView.processLabel.textContent = proxyView.selectedProcess || "未知软件"
  proxyView.list.innerHTML = visibleRows.slice(0, proxyView.limit).map((row) => {
    if (bySoftware) return proxySoftwareMarkup(row, total)
    const identity = destinationIdentity(row)
    return `<details class="proxy-row" data-route="${escapeHTML(identity)}"${opened.has(identity) ? " open" : ""}>
      <summary class="proxy-row-grid">
        <span class="proxy-app">${escapeHTML(row.process || "未知软件")}</span>
        <span class="proxy-node">${escapeHTML(row.outbound || "未知节点")}</span>
        <span class="proxy-target">${escapeHTML(row.target || "未知目标")}</span>
        ${proxyUsageMarkup(row.upload + row.download, total)}
      </summary>
      <div class="proxy-row-detail">${row.details.map(proxyRuleMarkup).join("")}</div>
    </details>`
  }).join("")
  proxyView.empty.hidden = visibleRows.length > 0
  proxyView.empty.textContent = rows.length
    ? (bySoftware ? "没有匹配的软件" : "没有匹配的代理路径")
    : "该时间范围内没有代理流量记录"
  proxyView.more.hidden = visibleRows.length <= proxyView.limit
  const unit = bySoftware ? "个软件" : "条路径"
  proxyView.count.textContent = visibleRows.length
    ? `显示 ${Math.min(visibleRows.length, proxyView.limit)} / ${visibleRows.length} ${unit} · 占比基于时段总量` : ""
}

proxyView.search.addEventListener("input", () => {
  proxyView.limit = 25
  renderProxyDestinations()
})
proxyView.range.addEventListener("change", () => {
  proxyView.limit = 25
  proxyView.customForm.hidden = proxyView.range.value !== "custom"
  if (!proxyView.customForm.hidden && !proxyView.customRange) {
    proxyView.start.value = nowLocalInputValue(-86400000)
    proxyView.end.value = nowLocalInputValue(0)
    proxyView.customRange = proxyCustomTimeRange()
  }
})
proxyView.customForm.addEventListener("submit", (event) => {
  event.preventDefault()
  const range = proxyCustomTimeRange()
  proxyView.rangeError.textContent = range ? "" : "请选择有效的时间范围"
  if (!range) return
  proxyView.customRange = range
  proxyView.limit = 25
  loadData()
})
proxyView.grouping.addEventListener("change", () => {
  proxyView.selectedProcess = null
  proxyView.limit = 25
  renderProxyDestinations()
})
proxyView.list.addEventListener("click", (event) => {
  const button = event.target.closest("button[data-proxy-process]")
  if (!button) return
  proxyView.selectedProcess = button.dataset.proxyProcess
  proxyView.grouping.value = "destination"
  proxyView.limit = 25
  renderProxyDestinations()
  proxyView.clearProcess.focus()
})
proxyView.clearProcess.addEventListener("click", () => {
  proxyView.selectedProcess = null
  proxyView.search.value = ""
  proxyView.limit = 25
  renderProxyDestinations()
  proxyView.grouping.focus()
})
proxyView.more.addEventListener("click", () => {
  proxyView.limit += 25
  renderProxyDestinations()
})
