#!/usr/bin/env bash
set -euo pipefail

source .buildkite/scripts/setup-go.sh
source .buildkite/scripts/setup-cli.sh "${1:?expected terraform or opentofu}"

case "$1" in
  terraform) export TF_ACC_PROVIDER_HOST=registry.terraform.io ;;
  opentofu) export TF_ACC_PROVIDER_HOST=registry.opentofu.org ;;
esac
# The test harness uses hashicorp/chalk for configs without required_providers,
# including import tests. This is a local test identity, not the published one.
export TF_ACC_PROVIDER_NAMESPACE=hashicorp

"$TF_ACC_TERRAFORM_PATH" version
go run gotest.tools/gotestsum --format testname -- \
  ./internal/provider/... -shuffle=on -count=1 -timeout 5m
