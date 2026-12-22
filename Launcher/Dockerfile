# Builds Rising2_Launcher.exe on Linux. No Windows SDK, no CGO.
#   .\build.ps1
# It passes the git version in as VERSION (.git is in the parent folder, so this build can't see it).
# A plain `docker build --output dist .` also works, but the app then shows "dev".
FROM golang:1.24.4-bookworm AS build
WORKDIR /src
ENV CGO_ENABLED=0
RUN go install github.com/tc-hib/go-winres@v0.3.3
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go test ./... && GOOS=windows go vet ./...
# Icon + manifest (DPI aware, common controls) -> rsrc_windows_amd64.syso, linked automatically.
ARG VERSION=
RUN go-winres make --in winres/winres.json --arch amd64 \
 && GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=true \
      -ldflags "-s -w -H windowsgui -X main.stamp=${VERSION}" \
      -o /out/Rising2_Launcher.exe .

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/rising2code/Rising2" \
      rising2.dockerfile="Launcher/Dockerfile"
COPY --from=build /out/ /
