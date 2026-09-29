FROM golang:1.23-alpine AS builder
ARG GOPROXY=https://proxy.golang.org,direct
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mirror-api ./cmd/api

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S mirror \
    && adduser -S -G mirror mirror \
    && mkdir -p /app/data \
    && chown -R mirror:mirror /app
WORKDIR /app
COPY --from=builder /out/mirror-api /usr/local/bin/mirror-api
USER mirror
EXPOSE 8080
ENTRYPOINT ["mirror-api"]
