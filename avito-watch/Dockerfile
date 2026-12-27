FROM golang:alpine AS builder

WORKDIR /src
COPY main.go .

RUN go mod init avito-watch && \
    go mod tidy && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /avito-watch .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --from=builder /avito-watch /app/avito-watch

CMD ["/app/avito-watch"]