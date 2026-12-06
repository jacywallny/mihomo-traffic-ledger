const proxyView = {
  range: document.getElementById("proxyRange"),
  search: document.getElementById("proxySearch"),
  list: document.getElementById("proxyRows"),
  empty: document.getElementById("proxyEmpty"),
  count: document.getElementById("proxyCount"),
  more: document.getElementById("proxyMore"),
  rows: [],
  limit: 25,
}

function proxyTimeRange() {
  const now = new Date()
  const range = proxyView.range.value
  const duration = range === "hour" ? 3600000 : 7 * 86400000
  const start = range === "today" ? new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
    : now.getTime() - duration
  return { start, end: now.getTime() }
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
    [row.process, row.outbound, row.target].some((field) => field.toLowerCase().includes(search)),
  )
  proxyView.list.innerHTML = matches.slice(0, proxyView.limit).map((row) => {
    const identity = destinationIdentity(row)
    const used = row.upload + row.download
    const percent = total ? used * 100 / total : 0
    const share = percent > 0 && percent < 0.1 ? "&lt;0.1%" : `${percent.toFixed(1)}%`
    return `<details class="proxy-row" data-route="${escapeHTML(identity)}"${opened.has(identity) ? " open" : ""}>
      <summary class="proxy-row-grid">
        <span class="proxy-app">${escapeHTML(row.process || "未知软件")}</span>
        <span class="proxy-node">${escapeHTML(row.outbound || "未知节点")}</span>
        <span class="proxy-target">${escapeHTML(row.target || "未知目标")}</span>
        <span class="proxy-usage">
          <span><strong>${formatBytes(used)}</strong> <small>${share}</small></span>
          <i aria-hidden="true" style="--share:${percent}%"></i>
        </span>
      </summary>
      <div class="proxy-row-detail">${row.details.map(proxyRuleMarkup).join("")}</div>
    </details>`
  }).join("")
  proxyView.empty.hidden = matches.length > 0
  proxyView.empty.textContent = rows.length ? "没有匹配的代理路径" : "该时间范围内没有代理流量记录"
  proxyView.more.hidden = matches.length <= proxyView.limit
  proxyView.count.textContent = matches.length ? `显示 ${Math.min(matches.length, proxyView.limit)} / ${matches.length} 条路径 · 占比基于时段总量` : ""
}

proxyView.search.addEventListener("input", () => {
  proxyView.limit = 25
  renderProxyDestinations()
})
proxyView.range.addEventListener("change", () => { proxyView.limit = 25 })
proxyView.more.addEventListener("click", () => {
  proxyView.limit += 25
  renderProxyDestinations()
})
