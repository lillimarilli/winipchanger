$ErrorActionPreference = "Stop"
Write-Host "1/3 Generiere App-Icon..." -ForegroundColor Cyan
go run . --gen-icon app.ico

Write-Host "2/3 Bette Windows-Ressourcen (.syso) ein..." -ForegroundColor Cyan
go run github.com/akavel/rsrc@latest -ico app.ico -manifest app.manifest -o rsrc_windows_amd64.syso

Write-Host "3/3 Kompiliere WinIPChanger.exe..." -ForegroundColor Cyan
go build -ldflags="-H=windowsgui -s -w" -o WinIPChanger.exe .

Write-Host "Fertig! -> $((Get-Item WinIPChanger.exe).FullName)" -ForegroundColor Green
