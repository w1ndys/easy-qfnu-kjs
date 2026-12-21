FROM golang:1.26.10-bookworm AS build

ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY} \
    GOTOOLCHAIN=local

WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./

ARG VERSION=dev
ARG REVISION=unknown
ARG BUILD_TIME=unknown
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -buildvcs=false \
    -ldflags="-s -w \
      -X 'github.com/w1ndys/easy-qfnu-kjs/backend/internal/buildinfo.Version=${VERSION}' \
      -X 'github.com/w1ndys/easy-qfnu-kjs/backend/internal/buildinfo.Revision=${REVISION}' \
      -X 'github.com/w1ndys/easy-qfnu-kjs/backend/internal/buildinfo.BuildTime=${BUILD_TIME}'" \
    -o /out/kjs ./cmd/kjs

FROM scratch

ARG VERSION=dev
ARG REVISION=unknown
ARG BUILD_TIME=unknown

LABEL org.opencontainers.image.title="easy-qfnu-kjs backend" \
      org.opencontainers.image.source="https://github.com/w1ndys/easy-qfnu-kjs" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.created="${BUILD_TIME}"

ENV TZ=Asia/Shanghai \
    HTTP_ADDR=0.0.0.0:8080

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/share/zoneinfo/Asia/Shanghai /usr/share/zoneinfo/Asia/Shanghai
COPY --from=build --chown=65532:65532 /out/kjs /app/kjs

WORKDIR /app
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/kjs"]
CMD ["serve"]
