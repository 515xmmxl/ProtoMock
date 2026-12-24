# syntax=docker/dockerfile:1

FROM node:22-alpine AS web
WORKDIR /app/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /app/internal/webui/dist ./internal/webui/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -tags webui -trimpath \
    -ldflags "-s -w -X github.com/515xmmxl/ProtoMock/internal/version.Version=${VERSION}" \
    -o /out/protomock ./cmd/protomock

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -H -u 10001 protomock && \
    mkdir -p /data && chown protomock:protomock /data
COPY --from=build /out/protomock /usr/local/bin/protomock
USER protomock
WORKDIR /data
ENV TZ=Asia/Shanghai
EXPOSE 3000 3100 1883
ENTRYPOINT ["protomock"]
CMD ["--config", "/data/protomock.yaml", "--open=false"]
