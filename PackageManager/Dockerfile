# Tests, then builds r2pkg.exe (Windows) and r2pkg (Linux).
#   docker build --output dist .
# With the public bucket built in:
#   docker build --output dist --build-arg STORE_URL=https://... .
FROM golang:1.24.4-bookworm AS src
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .

FROM src AS build
ARG STORE_URL=""
RUN test -z "$(gofmt -l .)" && go vet ./... && GOOS=windows go vet ./... && go test ./...
RUN mkdir /out \
 && GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.defaultStore=$STORE_URL" -o /out/r2pkg.exe ./cmd/r2pkg \
 && GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.defaultStore=$STORE_URL" -o /out/r2pkg ./cmd/r2pkg

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/rising2code/Rising2" \
      rising2.dockerfile="PackageManager/Dockerfile"
COPY --from=build /out/ /
