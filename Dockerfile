FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bbs-server ./cmd/bbs-server

FROM alpine:3.21

WORKDIR /app
RUN mkdir -p /app/data
COPY --from=builder /out/bbs-server /app/bbs-server

ENV BBS_ADDR=:2222 \
    BBS_HOST_KEY_PATH=/app/data/ssh_host_key \
    BBS_DB_PATH=/app/data/bbs.db

EXPOSE 2222
VOLUME ["/app/data"]

ENTRYPOINT ["/app/bbs-server"]
