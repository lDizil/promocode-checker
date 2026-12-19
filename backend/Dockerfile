FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS build
WORKDIR /src

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

COPY go.mod go.sum ./
RUN go mod download
COPY . .

RUN LDFLAGS="-s -w -X github.com/lDizil/promocode-checker/backend/internal/buildinfo.Version=${VERSION} -X github.com/lDizil/promocode-checker/backend/internal/buildinfo.Commit=${COMMIT} -X github.com/lDizil/promocode-checker/backend/internal/buildinfo.Date=${BUILD_DATE}" \
    && CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath -ldflags="${LDFLAGS}" -o /out/api ./cmd/api \
    && CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath -ldflags="${LDFLAGS}" -o /out/migrate ./cmd/migrate \
    && CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath -ldflags="${LDFLAGS}" -o /out/ingest ./cmd/ingest \
    && CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath -ldflags="${LDFLAGS}" -o /out/seed ./cmd/seed

FROM alpine:3.24

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

LABEL org.opencontainers.image.title="PromoCode Checker Backend" \
      org.opencontainers.image.description="Go Core API and database migrator for PromoCode Checker" \
      org.opencontainers.image.source="https://github.com/lDizil/promocode-checker" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}"

WORKDIR /app
RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app
COPY --from=build /out/api /out/migrate /out/ingest /out/seed /app/
COPY --from=build /src/config.yaml /app/
COPY --from=build /src/migrations/ /app/migrations/
USER app
EXPOSE 8080
CMD ["/app/api"]
