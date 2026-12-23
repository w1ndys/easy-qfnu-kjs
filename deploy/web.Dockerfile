FROM node:22.24.0-alpine AS build

ARG NPM_REGISTRY=https://registry.npmmirror.com
ARG VERSION=dev
ARG REVISION=unknown
ARG BUILD_TIME=unknown

WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm config set registry "$NPM_REGISTRY" \
    && npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build \
    && VERSION="$VERSION" REVISION="$REVISION" BUILD_TIME="$BUILD_TIME" node -e \
      "require('fs').writeFileSync('dist/version.json', JSON.stringify({version:process.env.VERSION,revision:process.env.REVISION,build_time:process.env.BUILD_TIME}) + '\n')"

FROM nginxinc/nginx-unprivileged:1.31-alpine

ARG VERSION=dev
ARG REVISION=unknown
ARG BUILD_TIME=unknown

LABEL org.opencontainers.image.title="easy-qfnu-kjs web" \
      org.opencontainers.image.source="https://github.com/w1ndys/easy-qfnu-kjs" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.created="${BUILD_TIME}"

COPY deploy/nginx/default.conf /etc/nginx/conf.d/default.conf
COPY deploy/nginx/locations.conf /etc/nginx/snippets/kjs-app.conf
COPY deploy/nginx/tls.conf /etc/nginx/tls.conf
COPY --from=build /src/dist /usr/share/nginx/html

USER 101:101
EXPOSE 8080
