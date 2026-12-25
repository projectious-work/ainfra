# syntax=docker/dockerfile:1
# Images of scripts/test-containers. The build context is the repository plus
# test/containers/extra-ca.pem, which is empty unless a proxy inspects TLS.
FROM golang:1.26.12-trixie@sha256:b2c8c53becd3d01a624909c470eb30447fd04bbdd6785b24dfc6ec9842f73045 AS build
WORKDIR /src
COPY . .
RUN cat test/containers/extra-ca.pem >> /etc/ssl/certs/ca-certificates.crt \
  && CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/ainfra ./test/hcloudmock/cmd/hcloud-mock

FROM python:3.12-trixie@sha256:6a5147c10864953ec4f0bfb231392018cf6eef451f6226a1355f8009864d4a31 AS download
ARG TARGETARCH
WORKDIR /src
COPY test/containers/extra-ca.pem test/containers/download.py test/containers/versions.json ./
RUN cat extra-ca.pem >> /etc/ssl/certs/ca-certificates.crt \
  && python3 download.py "$TARGETARCH" /tools tofu \
  && python3 -m zipfile -e /tools/tofu_*.zip /tools \
  && chmod 755 /tools/tofu \
  && python3 download.py "$TARGETARCH" /providers/registry.opentofu.org/hetznercloud/hcloud provider \
  && python3 download.py "$TARGETARCH" /k3s-images k3s-images

FROM openbao/openbao:2.7.4@sha256:6e7c059d654591ae0bc342e9d86d7f8e8c63ecc3353d1b7ea9087da302969908 AS openbao

# The machine of the operator: ainfra, its real tools, and the simulated
# Hetzner API. It has the full base image for ssh, git, and openssl.
FROM python:3.12-trixie@sha256:6a5147c10864953ec4f0bfb231392018cf6eef451f6226a1355f8009864d4a31 AS controller
COPY test/containers/extra-ca.pem /tmp/extra-ca.pem
RUN cat /tmp/extra-ca.pem >> /etc/ssl/certs/ca-certificates.crt \
  && PIP_CERT=/etc/ssl/certs/ca-certificates.crt pip install --no-cache-dir --root-user-action=ignore \
    ansible-core==2.21.2 ansible-runner==2.4.3 cryptography==50.0.0 \
  && useradd --create-home --uid 1000 --shell /bin/bash runner
COPY --from=openbao /usr/bin/bao /usr/local/bin/bao
COPY --from=download /tools/tofu /usr/local/bin/tofu
COPY --from=download /providers /opt/providers
COPY --from=build /out/ /usr/local/bin/
COPY templates /opt/templates
COPY test/containers/journey.py test/containers/flux_journey.py \
  test/containers/argocd_journey.py test/containers/versions.json /opt/
USER 1000
WORKDIR /home/runner
CMD ["sleep", "infinity"]

# A server: Debian 13 with systemd, in the state in which cloud-init of the
# template leaves it. systemd needs root.
FROM debian:trixie@sha256:db311a288aef4e4e0a3c2c1de9a948150774c7a16ac449fc117c899faff8902c AS node
ARG HTTPS_PROXY
COPY test/containers/extra-ca.pem /usr/local/share/ca-certificates/extra-ca.crt
COPY test/containers/prepare-node /tmp/prepare-node
RUN /tmp/prepare-node && rm /tmp/prepare-node
COPY --from=download /k3s-images /var/lib/rancher/k3s/agent/images
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]

# The separately operated Git server of the GitOps tests. It has an address outside
# the network of the cluster, because pods reach no other machine inside it.
FROM node AS git-server
RUN apt-get update \
  && apt-get install -y --no-install-recommends git \
  && rm -rf /var/lib/apt/lists/* \
  && useradd --create-home --shell /bin/bash git \
  && install -d -m 700 -o git -g git /home/git/.ssh \
  && git init --quiet --bare --initial-branch main /srv/git/clusters.git \
  && chown -R git:git /srv/git \
  && mkdir -p /run/sshd
STOPSIGNAL SIGTERM
CMD ["sh", "-c", "ssh-keygen -A && ip address add 192.0.2.10/32 dev lo && exec /usr/sbin/sshd -D -e"]
