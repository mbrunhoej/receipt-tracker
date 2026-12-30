FROM debian:trixie-slim

# Optional system dependencies
RUN apt-get update && apt-get install -y \
    build-essential ca-certificates git curl openssh-client docker.io bash-completion && \
    rm -rf /var/lib/apt/lists/*

# Go, for the backend services. When changing the version, copy the checksums from https://go.dev/dl/.
ARG GO_VERSION=1.27.5
RUN arch="$(dpkg --print-architecture)" && \
    case "$arch" in \
        amd64) sha256=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91 ;; \
        arm64) sha256=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb ;; \
        *) echo "No Go checksum for $arch" >&2; exit 1 ;; \
    esac && \
    curl -fsSLo /tmp/go.tar.gz "https://go.dev/dl/go${GO_VERSION}.linux-${arch}.tar.gz" && \
    echo "$sha256  /tmp/go.tar.gz" | sha256sum -c - && \
    tar -C /usr/local -xzf /tmp/go.tar.gz && \
    rm /tmp/go.tar.gz && \
    ln -s /usr/local/go/bin/go /usr/local/go/bin/gofmt /usr/local/bin/

# Set working directory
WORKDIR /workspace
