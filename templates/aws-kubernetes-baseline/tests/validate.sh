#!/bin/sh
set -eu

template_root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
repo_root=$(CDPATH='' cd -- "$template_root/../.." && pwd)
test_root=$(mktemp -d)
trap 'rm -rf -- "$test_root"' EXIT HUP INT TERM

cp -R "$template_root/tofu" "$test_root/tofu"
rm -rf "$test_root/tofu/.terraform"

python3 "$template_root/tests/policy.py"
tofu -chdir="$test_root/tofu" fmt -check
tofu -chdir="$test_root/tofu" init -backend=false -input=false
tofu -chdir="$test_root/tofu" validate
cp -R "$template_root/tests/tofu" "$test_root/tofu/tests"
tofu -chdir="$test_root/tofu" fmt -check -recursive
tofu -chdir="$test_root/tofu" test

# The host configuration is a copy. Only the node firewall differs, because the
# DNS resolver of AWS lies in the private network.
diff -r -x nftables.conf.j2 "$repo_root/templates/hetzner-kubernetes-baseline/ansible" \
  "$template_root/ansible"

ANSIBLE_LOCAL_TEMP=${ANSIBLE_LOCAL_TEMP:-/tmp/ainfra-ansible-local} \
ANSIBLE_REMOTE_TEMP=${ANSIBLE_REMOTE_TEMP:-/tmp/ainfra-ansible-remote} \
ansible-playbook --syntax-check \
  -i "$template_root/tests/fixtures/inventory.yaml" \
  -e "@$template_root/tests/syntax-vars.yaml" \
  "$template_root/ansible/site.yml"

XDG_CACHE_HOME=${XDG_CACHE_HOME:-/tmp/ainfra-xdg-cache} \
GOMODCACHE=${GOMODCACHE:-/tmp/ainfra-go-modcache} \
GOCACHE=${GOCACHE:-/tmp/ainfra-go-buildcache} \
  go run "$repo_root/cmd/ainfra" doctor template "$template_root" \
  --format json >/dev/null
