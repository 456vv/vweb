go mod tidy -compat=1.17
go get -u

set /p tags=CGO_ENABLED=0/go:build tags: || set "tags=yaegi_lib,dynamic_yaegi,dynamic_yaegi2"
set version=App/%date:~0,4%%date:~5,2%%date:~8,2%

set CGO_ENABLED=0

set GOOS=windows
set GOARCH=amd64
go build -o bin/vweb-yaegi-win-amd64.exe -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

set GOOS=linux
set GOARCH=amd64
go build -o bin/vweb-yaegi-linux-amd64 -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

set GOARCH=arm
set GOARM=7
go build -o bin/vweb-yaegi-linux-armv7 -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

set GOARCH=arm64
go build -o bin/vweb-yaegi-linux-arm64 -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

set GOARCH=mips
go build -o bin/vweb-yaegi-linux-mips -trimpath -ldflags="-s -w -X main.version=%version%" -tags=%tags% ./
go clean -cache

pause