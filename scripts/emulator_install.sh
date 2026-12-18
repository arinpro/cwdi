#!/usr/bin/env bash
# Installs the pinned AWS Emulator .deb on a Debian or Ubuntu x86_64 host
# (the CI integration job, ADR 0012). It checks the package's sha256
# against tools/versions.env, then its detached signature against the
# committed key, whose fingerprint is pinned too, before installing it.
# Usage: scripts/emulator_install.sh (needs curl, gpg and sudo)
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=tools/versions.env
. tools/versions.env

base=https://downloads.aws.com/aws-emulator/packages/aws-emulator/LTS
deb="aws-emulator_${AWS_EMULATOR_VERSION}-1_amd64.deb"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

curl -fsSL -o "$work/$deb" "$base/$deb"
curl -fsSL -o "$work/$deb.sig" "$base/$deb.sig"
sha256sum -c - < <(printf '%s  %s\n' "$AWS_EMULATOR_DEB_DIGEST" "$work/$deb")

export GNUPGHOME="$work/gnupg"
mkdir -m 700 "$GNUPGHOME"
gpg --batch --quiet --import tools/aws-emulator-key.asc
got=$(gpg --batch --with-colons --fingerprint | awk -F: '/^fpr:/ { print $10; exit }')
if [ "$got" != "$AWS_EMULATOR_SIGNER_FINGERPRINT" ]; then
  echo "emulator key fingerprint is $got, want $AWS_EMULATOR_SIGNER_FINGERPRINT" >&2
  exit 1
fi
gpg --batch --verify "$work/$deb.sig" "$work/$deb"

sudo dpkg -i "$work/$deb"
aws-emulator --version
