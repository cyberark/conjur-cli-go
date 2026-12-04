FROM golang:1.27-alpine AS builder
ENV GOFIPS140=latest

WORKDIR /src

COPY . .

RUN go build -o /conjur ./cmd/conjur

WORKDIR /src/vhs

RUN go build -o /uniq_frames .

FROM ghcr.io/charmbracelet/vhs:latest
LABEL org.opencontainers.image.authors="Palo Alto Networks Idira™"
LABEL id="conjur-cli-go-vhs-runner"

# The vhs image ships without a CA bundle, so `conjur init` against
# https://example.com in the init tape couldn't verify the server's certificate.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /conjur /usr/local/bin/conjur
COPY --from=builder /uniq_frames /usr/local/bin/uniq_frames

ENTRYPOINT ["./run_tests.sh"]
