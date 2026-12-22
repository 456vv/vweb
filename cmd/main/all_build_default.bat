go mod tidy -compat=1.17

set /p tags=CGO_ENABLED=0/go:build tags: || set "tags=yaegi_lib,dynamic_yaegi,dynamic_yaegi2,dynamic_wazy,dynamic_template"
set version=App/%date:~0,4%%date:~5,2%%date:~8,2%

set CGO_ENABLED=0

set GOOS=windows
set GOARCH=amd64
go build -o bin/vweb-win-amd64.exe -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

set GOOS=linux
set GOARCH=amd64
go build -o bin/vweb-linux-amd64 -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

set GOARCH=arm
set GOARM=7
go build -o bin/vweb-linux-armv7 -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

set GOARCH=arm64
go build -o bin/vweb-linux-arm64 -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

set GOARCH=mips
go build -o bin/vweb-linux-mips -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

pause