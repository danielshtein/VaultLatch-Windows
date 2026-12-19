@echo off
setlocal
cd /d "%~dp0" || exit /b 1
where go.exe >nul 2>nul || (echo Install Go 1.25 or newer from https://go.dev/dl/ && exit /b 1)
set "GOTOOLCHAIN=local"
set "GOPROXY=off"
set "GOWORK=off"
set "CGO_ENABLED=0"
set "GOOS=windows"
set "GOARCH=amd64"
if not exist build mkdir build || exit /b 1
go run -mod=vendor -buildvcs=false ./internal/resources || exit /b 1
go build -mod=vendor -buildvcs=false -trimpath -ldflags="-s -w -H=windowsgui" -o build\VaultLatch.exe . || exit /b 1
echo Built build\VaultLatch.exe
