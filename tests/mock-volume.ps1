if ($env:OS -eq "Windows_NT" -or !$IsLinux) { throw "Simulation is Linux-only." }
# In-memory doubles for the embedded script. Run from tests/test-volume.py in a child process.
$global:guidPath='\\?\Volume{00001111-2222-3333-4444-555566667777}\'
$global:locked=$env:VL_DISK_OP -eq 'open'
$global:formatted=$false
$global:protected=$env:VL_DISK_OP -in @('open','close')
function Import-Module { param($Name) }
function Start-Sleep { param($Milliseconds) }
function Get-DiskImage { param($ImagePath)
    @{Attached=$true;Number=91;StorageType='VHDX';DevicePath='\\.\PhysicalDrive91';Size=5368709120}
}
function Get-Disk { param($Number)
    @{Number=91;IsBoot=($env:SCENARIO -eq 'boot');Size=5368709120;PartitionStyle='RAW';NumberOfPartitions=0}
}
function Initialize-Disk { param($InputObject,$PartitionStyle,$Confirm)
    if ($env:VL_DISK_OP -ne 'new') {throw 'would initialize an existing image'}
}
function New-Partition {param($DiskNumber,[switch]$UseMaximumSize)
    if ($env:VL_DISK_OP -ne 'new') {throw 'wrong operation'}
    @{DiskNumber=91}
}
function Format-Volume {param($Partition,$FileSystem,$NewFileSystemLabel,$Confirm)
    if ($env:VL_DISK_OP -ne 'new') {throw 'would format an existing image'}
    $global:formatted=$true
}
function Get-Partition {param($DiskNumber)
    $d=@{DiskNumber=91;GptType='EBD0A0A2-B9E5-4433-87C0-68B6B72699C7';AccessPaths=@($global:guidPath)}
    if ($env:SCENARIO -eq 'letter') {$d.DriveLetter='V'}
    if ($env:SCENARIO -eq 'duplicate') {$d}
    $d
}
function Get-Volume { @{Path=$global:guidPath;FileSystem='NTFS'} }
function Get-CimInstance {param($Namespace,$ClassName)
    @{DeviceID='DUMMY'}
    if ($env:SCENARIO -ne 'missing') { @{DeviceID=$global:guidPath} }
}
function Invoke-CimMethod {param($InputObject,$MethodName,$Arguments)
    if ($InputObject.DeviceID -ne $global:guidPath) {throw 'foreign volume'}
    $r=@{ReturnValue=0}
    switch ($MethodName) {
        PrepareVolume {if (!$global:formatted) {throw 'unexpected prepare'}}
        ProtectKeyWithPassphrase {
            if ($env:SCENARIO -eq 'policy') {$r.ReturnValue=2150695040}
            $r.VolumeKeyProtectorID='test'
        }
        Encrypt {
            if ($Arguments.EncryptionMethod -ne 7 -or $Arguments.EncryptionFlags -ne 1) {throw 'wrong algorithm'}
            $global:protected=$true
        }
        GetLockStatus {$r.LockStatus=[int]$global:locked}
        UnlockWithPassphrase {
            if ($env:SCENARIO -eq 'wrong') {$r.ReturnValue=2150694951}
            if ($env:SCENARIO -ne 'stillLocked') {$global:locked=$false}
        }
        GetProtectionStatus {$r.ProtectionStatus=[int]$global:protected}
        GetConversionStatus {$r.ConversionStatus=1}
        GetKeyProtectors {$r.VolumeKeyProtectorID=@('test')}
        IsAutoUnlockEnabled {$r.IsAutoUnlockEnabled=($env:SCENARIO -eq 'auto')}
        GetEncryptionMethod {$r.EncryptionMethod=7;if ($env:SCENARIO -eq 'cipher') {$r.EncryptionMethod=6}}
        Lock {
            if ($Arguments.ForceDismount -ne $false -or $env:SCENARIO -eq 'busy') {throw 'busy'}
            $global:locked=$true
        }
        default {throw 'unknown method'}
    }
    return $r
}
. (Join-Path $PSScriptRoot '../Volume.ps1')
exit $LASTEXITCODE
