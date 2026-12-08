#!/usr/bin/env bash
# Source this file to configure Go for Linux amd64 CI workers.
export GOMODCACHE=/go-cache/mod
export GOCACHE=/go-cache/build
sudo mkdir -p "$GOMODCACHE" "$GOCACHE" /go-cache/provider-ci
# Preserve the existing ownership repair for persistent caches.
sudo chown -R "$(id -u):$(id -g)" /go-cache

GO_VERSION=1.26.0
# Older pipelines install into /go-cache/go-* without locking. Keep their tool
# directories separate so these jobs never read a partially extracted install.
GO_INSTALL_DIR=/go-cache/provider-ci/go-${GO_VERSION}
(
  # Separate agents on the same node share this cache.
  flock 9
  if [ ! -x "$GO_INSTALL_DIR/bin/go" ]; then
    echo "--- :golang: Installing Go ${GO_VERSION}"
    go_install_tmp=$(mktemp -d /go-cache/provider-ci/go-install.XXXXXX)
    trap 'rm -rf "$go_install_tmp"' EXIT
    curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz" -o "$go_install_tmp/go.tar.gz"
    tar -C "$go_install_tmp" -xzf "$go_install_tmp/go.tar.gz"
    mv "$go_install_tmp/go" "$GO_INSTALL_DIR"
  fi
) 9>"${GO_INSTALL_DIR}.lock"
export PATH="$GO_INSTALL_DIR/bin:$PATH"
go version
