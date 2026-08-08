FROM golang:1.26-bookworm AS swe
RUN apt-get update && apt-get install -y --no-install-recommends git make ca-certificates \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /swe
RUN git clone --depth 1 https://github.com/aloistr/swisseph.git . \
 && make libswe.a \
 && mkdir -p /ephe \
 && cp ephe/sepl_18.se1 ephe/semo_18.se1 ephe/seas_18.se1 /ephe/

FROM swe AS dev
WORKDIR /app
ENV CGO_ENABLED=1 \
    CGO_CFLAGS=-I/swe \
    CGO_LDFLAGS="-L/swe -lm" \
    SWE_EPHE_PATH=/ephe \
    TZ=Europe/Moscow
COPY go.mod go.sum ./
RUN go mod download
COPY . .

FROM dev AS builder
RUN go build -trimpath -o /out/bot ./cmd/bot

FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/*
COPY --from=builder /out/bot /app/bot
COPY --from=swe /ephe /app/ephe
ENV SWE_EPHE_PATH=/app/ephe TZ=Europe/Moscow
ENTRYPOINT ["/app/bot"]
