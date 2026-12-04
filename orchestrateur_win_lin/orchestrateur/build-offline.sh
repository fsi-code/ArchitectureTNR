#!/bin/sh
set -eu
cd "$(dirname "$0")"
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off CGO_ENABLED=0
go version
go test ./...
go vet ./...
go build -trimpath -o calypso-tnr .
