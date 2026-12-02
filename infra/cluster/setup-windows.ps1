param(
    [ValidateSet('Archives','Source','Compose')][string]$Mode,
    [string]$MtlsArchive,
    [string]$OtelArchive
)

$ErrorActionPreference = 'Stop'
$profile = 'security-monitor'
$root = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path

function Invoke-Checked([string]$Executable, [string[]]$Arguments) {
    & $Executable @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Executable fallo (codigo $LASTEXITCODE)."
    }
}

function Resolve-Archive([string]$Path, [string]$Pattern) {
    if ($Path) { return (Resolve-Path -LiteralPath $Path).Path }
    $images = Join-Path $PSScriptRoot 'images'
    $matches = @(Get-ChildItem -LiteralPath $images -Filter $Pattern -File -ErrorAction SilentlyContinue)
    if ($matches.Count -ne 1) {
        throw "Coloca un archivo $Pattern en $images o indica su ruta al ejecutar setup.bat."
    }
    return $matches[0].FullName
}

if (!$Mode) {
    if ($MtlsArchive -or $OtelArchive) {
        $Mode = 'Archives'
    } else {
        Write-Host '1. Minikube con los TAR de entrega'
        Write-Host '2. Minikube desde codigo fuente'
        Write-Host '3. Docker Compose desde codigo fuente'
        switch (Read-Host 'Elige una opcion') {
            '1' { $Mode = 'Archives' }
            '2' { $Mode = 'Source' }
            '3' { $Mode = 'Compose' }
            default { throw 'Opcion no valida.' }
        }
    }
}

if ($Mode -eq 'Compose') {
    $docker = (Get-Command docker.exe -ErrorAction SilentlyContinue).Source
    if (!$docker) { throw 'Instala Docker Desktop para usar Compose en Windows.' }
    $vbox = Join-Path $env:ProgramFiles 'Oracle\VirtualBox\VBoxManage.exe'
    if (Test-Path -LiteralPath $vbox -PathType Leaf) {
        $vms = Invoke-Checked $vbox @('list', 'runningvms')
        if ($vms -match '^"(security-monitor|k8s-control|k8s-worker)"') {
            throw 'Deten primero el cluster de VirtualBox para liberar memoria.'
        }
    }
    Push-Location $root
    try {
        Invoke-Checked $docker @('compose', 'config', '--quiet')
        Invoke-Checked $docker @('compose', '--parallel', '1', 'up', '--build', '--detach', '--wait', '--wait-timeout', '360')
        Write-Host 'Frontend: http://localhost:8080/'
        Start-Process 'http://localhost:8080/'
    }
    finally { Pop-Location }
    return
}

if ($Mode -eq 'Archives') {
    $mtls = Resolve-Archive $MtlsArchive 'security-monitor-mtls*.tar'
    $otel = Resolve-Archive $OtelArchive 'security-monitor-otel*.tar'
}
$minikube = (Get-Command minikube.exe -ErrorAction SilentlyContinue).Source
if (!$minikube) {
    $minikube = Join-Path $env:ProgramFiles 'Kubernetes\Minikube\minikube.exe'
    if (!(Test-Path -LiteralPath $minikube -PathType Leaf)) {
        throw 'Instala Minikube para Windows y vuelve a abrir la terminal.'
    }
}

$virtualbox = (Get-Command VBoxManage.exe -ErrorAction SilentlyContinue).Source
if (!$virtualbox) {
    $virtualbox = Join-Path $env:ProgramFiles 'Oracle\VirtualBox\VBoxManage.exe'
    if (!(Test-Path -LiteralPath $virtualbox -PathType Leaf)) {
        throw 'Instala VirtualBox antes de ejecutar setup.bat.'
    }
}
if (Get-Process -Name 'Docker Desktop','com.docker.backend' -ErrorAction SilentlyContinue) {
    throw 'Apaga Docker Desktop antes de arrancar Minikube con VirtualBox.'
}
$running = Invoke-Checked $virtualbox @('list', 'runningvms')
if ($running -match '^"k8s-(control|worker)"') {
    throw 'Apaga las VMs de Vagrant antes de arrancar Minikube.'
}

Invoke-Checked $minikube @('start', '-p', $profile, '--driver=virtualbox', '--container-runtime=containerd', '--cpus=2', '--memory=4096', '--disable-driver-mounts')
if ($Mode -eq 'Archives') {
    foreach ($archive in $mtls, $otel) {
        Invoke-Checked $minikube @('-p', $profile, 'image', 'load', $archive)
    }
} else {
    $sourceTag = 'source-' + [DateTime]::UtcNow.ToString('yyyyMMddHHmmssfff')
    Push-Location $root
    try {
        foreach ($name in 'events', 'detection', 'incidents', 'frontend', 'gateway') {
            $tag = "docker.io/security-monitor/${name}:$sourceTag"
            $file = if ($name -eq 'frontend') { 'frontend/Dockerfile' } else { "$name-backend/Dockerfile" }
            if ($name -eq 'gateway') {
                Invoke-Checked $minikube @('-p', $profile, 'image', 'build', '-t', $tag, './gateway')
            } else {
                Invoke-Checked $minikube @('-p', $profile, 'image', 'build', '-t', $tag, '-f', $file, '.')
            }
        }
    }
    finally { Pop-Location }
}

$temp = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))
Push-Location $temp.FullName
try {
    $encoding = [Text.UTF8Encoding]::new($false, $true)
    $manifestPath = Join-Path $PSScriptRoot 'kubernetes'
    $startInfo = [Diagnostics.ProcessStartInfo]::new()
    $startInfo.FileName = $minikube
    $startInfo.Arguments = ('-p {0} kubectl -- kustomize "{1}"' -f $profile, $manifestPath)
    $startInfo.UseShellExecute = $false
    $startInfo.RedirectStandardOutput = $true
    $startInfo.StandardOutputEncoding = $encoding
    $renderer = [Diagnostics.Process]::Start($startInfo)
    try {
        $manifest = $renderer.StandardOutput.ReadToEnd() -split '\r?\n'
        $renderer.WaitForExit()
        if ($renderer.ExitCode -ne 0) { throw "Kustomize fallo (codigo $($renderer.ExitCode))." }
    }
    finally { $renderer.Dispose() }
    if ($Mode -eq 'Source') {
        $manifest = $manifest -replace '(image: docker\.io/security-monitor/(events|detection|incidents|frontend|gateway):)(otel|mtls)$', ('$1' + $sourceTag)
    }
    [IO.File]::WriteAllLines((Join-Path $temp.FullName 'manifest.yaml'), [string[]]$manifest, $encoding)

    $files = @{
        'deploy.sh' = (Join-Path $PSScriptRoot 'deploy-minikube.sh')
        'provision.sh' = (Join-Path $PSScriptRoot 'provision-mtls.sh')
    }
    foreach ($name in $files.Keys) {
        $script = [IO.File]::ReadAllText($files[$name]).Replace("`r`n", "`n")
        [IO.File]::WriteAllText((Join-Path $temp.FullName $name), $script, $encoding)
    }

    $remote = '/tmp/security-monitor-deploy'
    Invoke-Checked $minikube @('-p', $profile, 'ssh', '--', "mkdir -p $remote && chmod 700 $remote")
    foreach ($file in 'manifest.yaml', 'deploy.sh', 'provision.sh') {
        Invoke-Checked $minikube @('-p', $profile, 'cp', $file, "$remote/$file")
    }
    Invoke-Checked $minikube @('-p', $profile, 'ssh', '--', "sudo bash $remote/deploy.sh")
    $ip = Invoke-Checked $minikube @('-p', $profile, 'ip')
    $url = "http://${ip}:30080/"
    Write-Host "Frontend: $url"
    Start-Process $url
}
finally {
    Pop-Location
    foreach ($file in 'manifest.yaml', 'deploy.sh', 'provision.sh') {
        $path = Join-Path $temp.FullName $file
        if (Test-Path -LiteralPath $path -PathType Leaf) { Remove-Item -LiteralPath $path }
    }
    [IO.Directory]::Delete($temp.FullName)
}