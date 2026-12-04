#!/bin/sh
set -eu
cd "$(dirname "$0")"
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GO111MODULE=on CGO_ENABLED=0
go version
go test -count=1 ./...
go build -trimpath -o tnr-collecteur .
