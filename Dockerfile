FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/internal/page/dist/ internal/page/dist/
ARG TARGETOS TARGETARCH
RUN mkdir /data && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /tasplug ./cmd/tasplug

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /tasplug /tasplug
COPY --from=build --chown=65532:65532 /data /data
COPY LICENSE /LICENSE
VOLUME /data
EXPOSE 1883 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s CMD ["/tasplug", "healthcheck"]
ENTRYPOINT ["/tasplug"]
