#!/usr/bin/env bash
# Source with terraform or opentofu. Versions/checksums are for Linux amd64.
case "${1:-}" in
  terraform)
    cli_binary=terraform
    cli_version=1.14.7
    cli_sha256=e8bbcefea8015156e04e2a325cde37a0b2fb761728bda548e2fe3b8ad7c18c96
    cli_url="https://releases.hashicorp.com/terraform/${cli_version}/terraform_${cli_version}_linux_amd64.zip"
    ;;
  opentofu)
    cli_binary=tofu
    # Reviewed 2026-12-07: includes the GHSA-fcgm-g35j-h6rw fix.
    # SHA256SUMS signature verified with OpenTofu's official signing key:
    # E3E6E43D84CB852EADB0051D0C0AF313E5FD9F80 (get.opentofu.org/opentofu.asc).
    cli_version=1.13.11
    cli_sha256=3bbd03884e96daa05e11c94ae3d785ba4506d945993c636868eb9b847e3298ba
    cli_url="https://github.com/opentofu/opentofu/releases/download/v${cli_version}/tofu_${cli_version}_linux_amd64.zip"
    ;;
  *)
    echo "usage: source setup-cli.sh terraform|opentofu" >&2
    return 2
    ;;
esac

# Isolate from older pipelines that populate /go-cache directly without locks.
mkdir -p /go-cache/provider-ci
cli_install_dir=/go-cache/provider-ci/${1}-${cli_version}-${cli_sha256}
(
  flock 9
  if [ ! -x "$cli_install_dir/$cli_binary" ]; then
    echo "--- Installing ${1} ${cli_version}"
    cli_install_tmp=$(mktemp -d /go-cache/provider-ci/cli-install.XXXXXX)
    trap 'rm -rf "$cli_install_tmp"' EXIT
    curl -fsSL "$cli_url" -o "$cli_install_tmp/cli.zip"
    echo "$cli_sha256  $cli_install_tmp/cli.zip" | sha256sum --check --strict -
    mkdir "$cli_install_tmp/bin"
    unzip -q "$cli_install_tmp/cli.zip" "$cli_binary" -d "$cli_install_tmp/bin"
    mv "$cli_install_tmp/bin" "$cli_install_dir"
  fi
) 9>"${cli_install_dir}.lock"

export TF_ACC_TERRAFORM_PATH="$cli_install_dir/$cli_binary"
export PATH="$cli_install_dir:$PATH"
