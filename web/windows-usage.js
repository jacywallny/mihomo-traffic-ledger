const usageForm = document.getElementById("windowsUsageForm")
const usageMode = document.getElementById("windowsUsageMode")
const usageDate = document.getElementById("windowsUsageDate")
const usageStart = document.getElementById("windowsUsageStart")
const usageEnd = document.getElementById("windowsUsageEnd")
const usageSubmit = document.getElementById("windowsUsageSubmit")
const usageStatus = document.getElementById("windowsUsageStatus")
const usagePeriod = document.getElementById("windowsUsagePeriod")
const usageTotals = ["Total", "Download", "Upload"].map((label) => document.getElementById(`windowsUsage${label}`))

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

async function loadWindowsUsage() {
  const [start, end] = selectedWindowsRange()
  usagePeriod.hidden = true
  usageTotals.forEach((element) => { element.textContent = "—" })
  if (!Number.isFinite(start) || !Number.isFinite(end) || start >= end || start >= Date.now() || end - start > 31 * 86400000) {
    usageStatus.textContent = "请选择有效的时间范围，最长 31 天。"
    return
  }
  usageSubmit.disabled = true
  usageStatus.textContent = "正在读取 Windows 用量记录…"
  try {
    const response = await fetch(`/api/windows/usage?${new URLSearchParams({ start, end })}`)
    if (!response.ok) throw new Error("Windows usage query failed")
    const usage = await response.json()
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
    usageStatus.textContent = "暂时无法读取 Windows 历史用量。"
  } finally {
    usageSubmit.disabled = false
  }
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
loadWindowsUsage()
