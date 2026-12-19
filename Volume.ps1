# Embedded into VaultLatch. Called by its elevated storage helper with a binary stdin pipe.
# No password in arguments, environment, disk files or PowerShell history.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$WarningPreference = 'SilentlyContinue'
$env:PSModulePath = Join-Path $PSHOME 'Modules'
$ns = 'root/CIMV2/Security/MicrosoftVolumeEncryption'
$diskNum = [int]$env:VL_DISK_NUMBER
$image = $env:VL_DISK_FILE
$primary = [guid]'EBD0A0A2-B9E5-4433-87C0-68B6B72699C7'
$secret = $null
$step = 'Storage modules'
function Assert-Image {
    $i = Get-DiskImage -ImagePath $image
    $d = Get-Disk -Number $diskNum
    if (!$i.Attached -or $null -eq $i.Number -or $i.Number -ne $diskNum -or [string]$i.StorageType -notin @('VHDX','3') -or
        $i.DevicePath -ne ('\\.\PhysicalDrive' + $diskNum) -or $i.Size -ne 5368709120 -or
        $d.IsBoot -or $d.IsSystem -or $d.Size -ne 5368709120 -or $d.IsOffline -or $d.IsReadOnly) {
        throw 'Virtual disk identity or size mismatch.'
    }
}
function Get-VolumeIdentity {
    Assert-Image
    $parts = @(Get-Partition -DiskNumber $diskNum | Where-Object { $_.GptType -and [guid]$_.GptType -eq $primary })
    if ($parts.Count -gt 1) { throw 'Ambiguous GPT data partition.' }
    if ($parts.Count -eq 0) { return }
    $p = $parts[0]
    if ($p.IsBoot -or $p.IsSystem -or $p.DiskNumber -ne $diskNum -or $p.DriveLetter -match '[A-Za-z]') {
        throw 'Unexpected partition or drive letter.'
    }
    $paths = @($p.AccessPaths | Where-Object { $_ -match '^\\\\\?\\Volume\{[a-f0-9-]{36}\}\\$' })
    if ($paths.Count -eq 0) {
        $paths = @($p | Get-Volume -ErrorAction SilentlyContinue | ForEach-Object { $_.Path } | Where-Object { $_ -match '^\\\\\?\\Volume\{[a-f0-9-]{36}\}\\$' })
    }
    if ($paths.Count -gt 1) { throw 'Ambiguous volume identity.' }
    if ($paths.Count -eq 1) { return $paths[0] }
}
function Invoke-Volume([string]$method, [hashtable]$params = @{}) {
    if ($params.Count -gt 0) {
        $result = Invoke-CimMethod -InputObject $volume -MethodName $method -Arguments $params
    } else {
        $result = Invoke-CimMethod -InputObject $volume -MethodName $method
    }
    if ($null -eq $result.ReturnValue -or $result.ReturnValue -ne 0) {
        throw ('{0} failed (0x{1:X8}).' -f $method,$result.ReturnValue)
    }
    return $result
}
function Get-Secret {
    $stream = [Console]::OpenStandardInput()
    $s = New-Object System.Security.SecureString
    while (($lo = $stream.ReadByte()) -ge 0) {
        $hi = $stream.ReadByte()
        if ($hi -lt 0 -or $s.Length -ge 256) { throw 'Invalid secret.' }
        $s.AppendChar([char]($lo + ($hi * 256)))
    }
    if ($s.Length -lt 1) { throw 'Missing password.' }
    $s.MakeReadOnly()
    return $s
}
try {
    Import-Module Storage
    Import-Module CimCmdlets
    $step = 'VHDX identification'
    # PnP enumeration can trail the attach operation.
    for ($retry = 0; $retry -lt 12; $retry++) {
        try { Assert-Image; break }
        catch { if ($retry -eq 11) { throw }; Start-Sleep -Milliseconds 250 }
    }
    if ($env:VL_DISK_OP -notin @('new','open','retry','close')) { throw 'Invalid operation.' }
    if ($env:VL_DISK_OP -ne 'close') { $secret = Get-Secret }
    if ($env:VL_DISK_OP -eq 'new') {
        Assert-Image
        $step = 'Create GPT and NTFS'
        $d = Get-Disk -Number $diskNum
        if ($d.PartitionStyle -ne 'RAW' -or $d.NumberOfPartitions -gt 0) { throw 'Expected a new RAW disk.' }
        Initialize-Disk -InputObject $d -PartitionStyle GPT -Confirm:$false | Out-Null
        Assert-Image
        $p = New-Partition -DiskNumber $diskNum -UseMaximumSize
        Assert-Image
        Format-Volume -Partition $p -FileSystem NTFS -NewFileSystemLabel VaultLatch -Confirm:$false | Out-Null
        Assert-Image
    }
    $step = 'Locate BitLocker volume by disk and GUID'
    for ($n = 0; $n -lt 24; $n++) {
        $id = Get-VolumeIdentity
        if ($id) {
            $matchesForDisk = @(Get-CimInstance -Namespace $ns -ClassName Win32_EncryptableVolume | Where-Object { $_.DeviceID -eq $id })
            if ($matchesForDisk.Count -eq 1) { break }
        }
        Start-Sleep -Milliseconds 250
    }
    if ($n -ge 24) { throw 'No unique BitLocker volume found for this disk.' }
    $volume = $matchesForDisk[0]
    if ($id -ne (Get-VolumeIdentity)) { throw 'Volume identity changed.' }
    if ($env:VL_DISK_OP -eq 'close') {
        $step = 'BitLocker lock'
        if ($id -ne $env:VL_EXPECTED_VOLUME) { throw 'Wrong volume for lock.' }
        if ((Invoke-Volume GetLockStatus).LockStatus -ne 1) {
            Invoke-Volume Lock @{ForceDismount=$false} | Out-Null
        }
        if ((Invoke-Volume GetLockStatus).LockStatus -ne 1) { throw 'Lock unconfirmed.' }
        exit 0
    }
    if ($env:VL_DISK_OP -in @('new','retry')) {
        $step = 'Prepare BitLocker on the new disk'
        if ($env:VL_DISK_OP -eq 'new') {
            Invoke-Volume PrepareVolume @{DiscoveryVolumeType='<default>';ForceEncryptionType=[uint32]1} | Out-Null
        }
        $step = 'BitLocker password policy'
        try {
            $result = Invoke-CimMethod -InputObject $volume -MethodName ProtectKeyWithPassphrase -Arguments @{Passphrase=([System.Net.NetworkCredential]::new('', $secret)).Password}
        } catch { throw ('Password protector creation failed (0x{0:X8}).' -f $_.Exception.HResult) }
        if ($result.ReturnValue -in @(2150695040,2150695041)) { exit 24 }
        if ($result.ReturnValue -ne 0 -or !$result.VolumeKeyProtectorID) { throw ('Password protector error (0x{0:X8}).' -f $result.ReturnValue) }
        $step = 'Encrypt new NTFS volume'
        Invoke-Volume Encrypt @{EncryptionMethod=[uint32]7; EncryptionFlags=[uint32]1} | Out-Null
    } else {
        $step = 'Check BitLocker lock status'
        if ((Invoke-Volume GetLockStatus).LockStatus -ne 1) { throw 'Expected a locked volume. Check BitLocker auto-unlock.' }
        $step = 'BitLocker unlock'
        try {
            $result = Invoke-CimMethod -InputObject $volume -MethodName UnlockWithPassphrase -Arguments @{Passphrase=([System.Net.NetworkCredential]::new('', $secret)).Password}
        } catch { throw ('BitLocker CIM call failed (0x{0:X8}).' -f $_.Exception.HResult) }
        if ($result.ReturnValue -eq 2150694951) { exit 23 }
        if ($result.ReturnValue -ne 0) { throw ('BitLocker error 0x{0:X8}.' -f $result.ReturnValue) }
    }
    $secret.Dispose()
    $secret = $null
    $step = 'Verify BitLocker and NTFS'
    if ((Invoke-Volume GetLockStatus).LockStatus -ne 0) { throw 'Unlock unconfirmed.' }
    $deadline = [DateTime]::UtcNow.AddMinutes(5)
    do {
        $status = (Invoke-Volume GetConversionStatus @{PrecisionFactor=[uint32]0}).ConversionStatus
        if ($status -eq 1 -and (Invoke-Volume GetProtectionStatus).ProtectionStatus -eq 1) { break }
        if ([DateTime]::UtcNow -gt $deadline -or $status -notin @(1,2)) { throw 'BitLocker is not fully enabled.' }
        Start-Sleep -Milliseconds 500
    } while ($true)
    $keys = (Invoke-Volume GetKeyProtectors @{KeyProtectorType=[uint32]8}).VolumeKeyProtectorID
    if (!$keys -or (Invoke-Volume IsAutoUnlockEnabled).IsAutoUnlockEnabled -ne $false -or
        (Invoke-Volume GetEncryptionMethod).EncryptionMethod -ne 7 -or $id -ne (Get-VolumeIdentity)) {
        throw 'Check password protector, auto-unlock and XTS-AES-256.'
    }
    $fs = @(Get-Volume | Where-Object { $_.Path -eq $id })
    if ($fs.Count -ne 1 -or $fs[0].FileSystem -ne 'NTFS') { throw 'Expected one NTFS volume.' }
    [Console]::Out.Write($id)
} catch {
    $errBytes = [Text.Encoding]::UTF8.GetBytes(('{0} (0x{1:X8}) - {2}' -f $step,$_.Exception.HResult,$_.Exception.Message))
    [Console]::OpenStandardError().Write($errBytes,0,$errBytes.Length)
    exit 1
} finally {
    if ($null -ne $secret) { $secret.Dispose() }
}
exit 0
