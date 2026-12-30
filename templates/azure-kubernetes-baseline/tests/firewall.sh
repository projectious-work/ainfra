#!/bin/sh
# Load the rendered node firewall into isolated network namespaces and check
# which connections a pod can open. Needs Linux, root, ip, nft, and python3.
set -eu

template_root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
test_root=$(mktemp -d)
prefix="ainfra-fw-$$"
pids=""

cleanup() {
  for pid in $pids; do kill "$pid" 2>/dev/null || true; done
  for ns in node pod peer; do ip netns del "$prefix-$ns" 2>/dev/null || true; done
  rm -rf -- "$test_root"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

private_cidr=10.42.0.0/16
cluster_cidr=10.52.0.0/16
sed -e "s|{{ ainfra_private_cidr }}|$private_cidr|g" \
  -e "s|{{ k3s_cluster_cidr }}|$cluster_cidr|g" \
  -e 's|{{ ainfra_ssh_port }}|22|g' \
  "$template_root/ansible/roles/firewall/templates/nftables.conf.j2" \
  >"$test_root/rules.nft"
if grep -q '{{' "$test_root/rules.nft"; then
  echo "firewall template has a variable this test does not render" >&2
  exit 1
fi

in_ns() {
  ns=$1
  shift
  ip netns exec "$prefix-$ns" "$@"
}

# pod -- cni0 [node] eth0 -- peer (another node, and an external address)
for ns in node pod peer; do
  ip netns add "$prefix-$ns"
  ip -n "$prefix-$ns" link set lo up
done
ip -n "$prefix-node" link add cni0 type veth peer name eth0 netns "$prefix-pod"
ip -n "$prefix-node" link add eth0 type veth peer name eth0 netns "$prefix-peer"
ip -n "$prefix-node" addr add 10.52.0.1/24 dev cni0
ip -n "$prefix-node" addr add 10.42.0.11/16 dev eth0
ip -n "$prefix-pod" addr add 10.52.0.5/24 dev eth0
ip -n "$prefix-peer" addr add 10.42.0.12/16 dev eth0
ip -n "$prefix-peer" addr add 192.0.2.2/32 dev lo
ip -n "$prefix-peer" addr add 168.63.129.16/32 dev lo
ip -n "$prefix-peer" addr add 169.254.169.254/32 dev lo
ip -n "$prefix-node" link set cni0 up
for ns in node pod peer; do ip -n "$prefix-$ns" link set eth0 up; done
ip -n "$prefix-pod" route add default via 10.52.0.1
for address in 192.0.2.2 168.63.129.16 169.254.169.254; do
  ip -n "$prefix-node" route add "$address" via 10.42.0.12
done
ip -n "$prefix-peer" route add "$cluster_cidr" via 10.42.0.11
in_ns node sh -c 'echo 1 >/proc/sys/net/ipv4/ip_forward'

cat >"$test_root/listen.py" <<'PY'
import selectors, socket, sys
selector = selectors.DefaultSelector()
for port in map(int, sys.argv[2:]):
    server = socket.create_server(("0.0.0.0", port))
    selector.register(server, selectors.EVENT_READ)
# Each address belongs to one namespace. The answer must come from it.
datagram = []
for address in (("168.63.129.16", 53), ("168.63.129.16", 123), ("10.42.0.11", 8472)):
    server = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        server.bind(address)
    except OSError:
        server.close()
        continue
    datagram.append(server)
    selector.register(server, selectors.EVENT_READ)
open(sys.argv[1], "w").close()
while True:
    for key, _ in selector.select():
        if key.fileobj in datagram:
            key.fileobj.sendto(b"answer", key.fileobj.recvfrom(64)[1])
        else:
            key.fileobj.accept()[0].close()
PY
cat >"$test_root/connect.py" <<'PY'
import socket, sys
address, (port, _, protocol) = sys.argv[1], sys.argv[2].partition("/")
try:
    if protocol == "udp":
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as client:
            client.settimeout(1)
            client.sendto(b"question", (address, int(port)))
            client.recv(64)
    else:
        socket.create_connection((address, int(port)), timeout=1).close()
except OSError:
    sys.exit(1)
PY
for ns in node peer pod; do
  in_ns "$ns" python3 "$test_root/listen.py" "$test_root/$ns.ready" \
    22 53 80 443 2379 6443 10250 32526 &
  pids="$pids $!"
done
for ns in node peer pod; do
  tries=0
  until [ -e "$test_root/$ns.ready" ]; do
    tries=$((tries + 1))
    [ "$tries" -le 50 ] || { echo "listener in $ns did not start" >&2; exit 1; }
    sleep 0.1
  done
done

failed=0
check() {
  expected=$1 source=$2 address=$3 port=$4 label=$5
  actual=blocked
  if in_ns "$source" python3 "$test_root/connect.py" "$address" "$port"; then
    actual=open
  fi
  if [ "$actual" != "$expected" ]; then
    echo "FAIL: $label is $actual, expected $expected" >&2
    failed=1
  fi
}

# Without rules everything must connect, or a later "blocked" proves nothing.
for target in "10.42.0.11 22" "10.42.0.12 2379" "192.0.2.2 443" \
  "169.254.169.254 80" "168.63.129.16 80" "168.63.129.16 32526" \
  "168.63.129.16 53/udp" "168.63.129.16 123/udp" "10.42.0.11 8472/udp"; do
  # shellcheck disable=SC2086
  check open pod $target "unfiltered $target"
done
check open peer 10.52.0.5 80 "unfiltered pod"

# Rules of other programs, such as K3s, must survive loading and reloading.
in_ns node nft add table ip other_program
in_ns node nft -f "$test_root/rules.nft"
in_ns node nft -f "$test_root/rules.nft"
if ! in_ns node nft list table ip other_program >/dev/null; then
  echo "FAIL: loading the firewall removed another program's rules" >&2
  failed=1
fi

check open pod 192.0.2.2 443 "pod to external service"
check open pod 10.42.0.11 6443 "pod to API on its node"
check open pod 10.42.0.12 6443 "pod to API on another node"
check open pod 10.42.0.11 10250 "pod to kubelet on its node"
check open pod 10.42.0.12 10250 "pod to kubelet on another node"
check blocked pod 10.42.0.11 22 "pod to SSH on its node"
check blocked pod 10.42.0.12 22 "pod to SSH on another node"
check blocked pod 10.42.0.11 2379 "pod to etcd on its node"
check blocked pod 10.42.0.12 2379 "pod to etcd on another node"
check open pod 168.63.129.16 53 "pod to Azure DNS"
check open pod 168.63.129.16 53/udp "pod to Azure DNS over UDP"
check blocked pod 168.63.129.16 123/udp "pod to another UDP port of the Azure platform"
check open peer 10.42.0.11 8472/udp "private network to VXLAN"
check blocked pod 10.42.0.11 8472/udp "pod to VXLAN on its node"
check blocked pod 168.63.129.16 80 "pod to Azure agent service"
check blocked pod 168.63.129.16 32526 "pod to Azure agent settings"
check blocked pod 169.254.169.254 80 "pod to Azure instance metadata"
check open node 169.254.169.254 80 "node to Azure instance metadata"
check blocked peer 10.52.0.5 80 "private network directly to pod"
check open peer 10.42.0.11 22 "private network to node SSH"
check blocked peer 10.42.0.11 80 "private network to undeclared node port"

[ "$failed" -eq 0 ] || exit 1
echo "node firewall connection checks passed"
