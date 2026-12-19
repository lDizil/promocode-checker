FROM node:22-bookworm-slim AS build
WORKDIR /app

COPY runners/web/package.json runners/web/package-lock.json ./
RUN npm ci

COPY runners/web/tsconfig.json runners/web/tsconfig.build.json ./
COPY runners/web/src ./src
RUN npm run build && npm prune --omit=dev

FROM mcr.microsoft.com/playwright:v1.65.1-noble

ARG VERSION=0.1.0
ARG COMMIT=none
ARG BUILD_DATE=unknown

LABEL org.opencontainers.image.title="PromoCode Checker Farm Web Runner" \
      org.opencontainers.image.description="Playwright Desktop & Mobile Web Runner Node (gRPC Agent) for Checker Farm" \
      org.opencontainers.image.source="https://github.com/lDizil/promocode-checker" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}"

WORKDIR /app

COPY --from=build --chown=pwuser:pwuser /app/package.json /app/package-lock.json ./
COPY --from=build --chown=pwuser:pwuser /app/node_modules ./node_modules
COPY --from=build --chown=pwuser:pwuser /app/dist ./dist
COPY --chown=pwuser:pwuser proto/farm/v1/runner.proto /app/proto/farm/v1/runner.proto

ENV NODE_ENV=production \
    FARM_PROTO_PATH=/app/proto/farm/v1/runner.proto \
    FARM_HEADLESS=true \
    FARM_WEB_SLOTS=1 \
    FARM_MAX_CONCURRENT_BROWSERS=1

USER pwuser

CMD ["node", "dist/index.js"]
