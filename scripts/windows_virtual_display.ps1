$ErrorActionPreference = 'Stop'

# Install a pinned, signed indirect display driver (Virtual Display Driver 26.12.3)
# on a disposable CI runner so parity can test moving a window across two active
# monitors with different scale factors.
$vddUrl = "https://github.com/VirtualDrivers/Virtual-Display-Driver/releases/download/26.12.3/VirtualDisplayDriver-x64.Driver.Only.zip"
$vddWant = "9238068c6288e05445381e7bfb111d71e1a554d44f5f9293d5156d181c83c066"
Invoke-WebRequest -Uri $vddUrl -OutFile "$env:RUNNER_TEMP\vdd.zip"
$got = (Get-FileHash "$env:RUNNER_TEMP\vdd.zip" -Algorithm SHA256).Hash.ToLowerInvariant()
if ($got -ne $vddWant) { throw "VDD SHA256 mismatch: $got" }
Expand-Archive "$env:RUNNER_TEMP\vdd.zip" -DestinationPath "$env:RUNNER_TEMP\vdd" -Force

$nefUrl = "https://github.com/nefarius/nefcon/releases/download/v1.21.1/nefcon_v1.21.1.zip"
$nefWant = "28292f4b1417484db6ad23c47ffc18ea99d3de3bdb3bbbe60c8ed11703a3780a"
Invoke-WebRequest -Uri $nefUrl -OutFile "$env:RUNNER_TEMP\nefcon.zip"
$got = (Get-FileHash "$env:RUNNER_TEMP\nefcon.zip" -Algorithm SHA256).Hash.ToLowerInvariant()
if ($got -ne $nefWant) { throw "nefcon SHA256 mismatch: $got" }
Expand-Archive "$env:RUNNER_TEMP\nefcon.zip" -DestinationPath "$env:RUNNER_TEMP\nefcon" -Force

New-Item -ItemType Directory -Force -Path "C:\VirtualDisplayDriver" | Out-Null
@"
<?xml version='1.0' encoding='utf-8'?>
<vdd_settings>
    <monitors><count>1</count></monitors>
    <gpu><friendlyname>default</friendlyname></gpu>
    <global><g_refresh_rate>60</g_refresh_rate></global>
    <resolutions>
        <resolution><width>1920</width><height>1080</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1280</width><height>800</height><refresh_rate>60</refresh_rate></resolution>
        <resolution><width>1024</width><height>768</height><refresh_rate>60</refresh_rate></resolution>
    </resolutions>
</vdd_settings>
"@ | Set-Content -Path "C:\VirtualDisplayDriver\vdd_settings.xml" -Encoding UTF8

# Import the catalog signer certificate into TrustedPublisher so pnputil runs
# non-interactively on a headless runner.
$cat = Get-ChildItem -Recurse "$env:RUNNER_TEMP\vdd" -Filter *.cat | Select-Object -First 1
$inf = Get-ChildItem -Recurse "$env:RUNNER_TEMP\vdd" -Filter *.inf | Select-Object -First 1
$sig = Get-AuthenticodeSignature $cat.FullName
$store = New-Object System.Security.Cryptography.X509Certificates.X509Store("TrustedPublisher", "LocalMachine")
$store.Open("ReadWrite")
$store.Add($sig.SignerCertificate)
$store.Close()

$nefcon = Get-ChildItem -Recurse "$env:RUNNER_TEMP\nefcon" -Filter nefconw.exe | Where-Object { $_.FullName -like "*x64*" } | Select-Object -First 1
pnputil.exe /add-driver "$($inf.FullName)" /install | Out-Host
& $nefcon.FullName --create-device-node --hardware-id "Root\MttVDD" --class-name "Display" --class-guid "4d36e968-e325-11ce-bfc1-08002be10318" | Out-Host
& $nefcon.FullName --install-driver --inf-path "$($inf.FullName)" | Out-Host
Start-Sleep -Seconds 5

Add-Type -AssemblyName System.Windows.Forms
$screens = [System.Windows.Forms.Screen]::AllScreens
$screens | Format-List DeviceName, Primary, Bounds, WorkingArea
if ($screens.Count -lt 2) {
    throw "Expected at least 2 active screens after installing Virtual Display Driver, got $($screens.Count)"
}
