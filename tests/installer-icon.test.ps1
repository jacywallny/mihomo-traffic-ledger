param(
    [Parameter(Mandatory)]
    [string]$SetupPath
)

$ErrorActionPreference = 'Stop'
$setup = (Resolve-Path -LiteralPath $SetupPath).Path
$appDir = Join-Path $env:LOCALAPPDATA 'ClashTrafficMonitor\app'
$target = Join-Path $appDir 'ClashTrafficMonitor.exe'
$icon = Join-Path $appDir 'ClashTrafficLedger.ico'
$name = 'Clash 软件流量账本'
$programs = [Environment]::GetFolderPath('Programs')
$desktop = [Environment]::GetFolderPath('DesktopDirectory')
$links = @((Join-Path $programs "$name\$name.lnk"), (Join-Path $desktop "$name.lnk"))
$sourceHash = (Get-FileHash -LiteralPath (Join-Path $PSScriptRoot '..\installer\ClashTrafficLedger.ico')).Hash
$shell = New-Object -ComObject WScript.Shell

function Install-AndCheckShortcutIcons([string]$Stage) {
    $process = Start-Process -FilePath $setup -ArgumentList '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', '/TASKS=desktopicon' -Wait -PassThru
    if ($process.ExitCode -ne 0) { throw "$Stage installer exited with $($process.ExitCode)." }
    if ((Get-FileHash -LiteralPath $icon).Hash -ne $sourceHash) { throw "$Stage installed the wrong icon." }
    foreach ($link in $links) {
        if (-not (Test-Path -LiteralPath $link -PathType Leaf)) { throw "$Stage did not create $link." }
        $shortcut = $shell.CreateShortcut($link)
        if ($shortcut.TargetPath -ne $target -or $shortcut.IconLocation -ne "$icon,0") {
            throw "$Stage created an unexpected shortcut at $link. Target: $($shortcut.TargetPath). Icon: $($shortcut.IconLocation)."
        }
    }
    Write-Host "$Stage verified the installed ICO and both shortcuts."
}

foreach ($path in @($appDir) + $links) {
    if (Test-Path -LiteralPath $path) { throw "The test needs a clean installer environment. Found $path." }
}

Install-AndCheckShortcutIcons 'Fresh install'

# Recreate the old installer's default icon setting before running Setup again.
foreach ($link in $links) {
    $shortcut = $shell.CreateShortcut($link)
    $shortcut.IconLocation = "$target,0"
    $shortcut.Save()
}
Install-AndCheckShortcutIcons 'Upgrade'
