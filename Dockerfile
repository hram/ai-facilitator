# syntax=docker/dockerfile:1
FROM golang:1.27.5-alpine AS builder
WORKDIR /src
ENV CGO_ENABLED=0 GOMAXPROCS=2 GOMEMLIMIT=512MiB
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY prompts/ prompts/
COPY skills/ skills/
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -p 1 -trimpath -ldflags="-s -w" -o /out/facilitator ./cmd/facilitator

FROM scratch
WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/facilitator /app/facilitator
COPY examples/ examples/
COPY fixtures/ fixtures/
COPY evaluation/ evaluation/
USER 10001:10001
ENTRYPOINT ["/app/facilitator"]
CMD ["telegram", "run"]
