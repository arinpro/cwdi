#!/usr/bin/env bash
# Installs the pinned AWS Emulator .deb on a Debian or Ubuntu x86_64 host
# (the CI integration job, ADR 0012). It checks the package's sha256
# against tools/versions.env, then that its detached signature was made by
# the key whose fingerprint is pinned there, before installing it.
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
# A good signature isn't enough: it must come from the pinned key, not
# any other key the file might hold, and that key must be neither expired
# nor revoked (GOODSIG). VALIDSIG's last field is the signing key's
# primary fingerprint.
status=$(gpg --batch --status-fd 1 --verify "$work/$deb.sig" "$work/$deb" 2>"$work/gpg.err") ||
  { cat "$work/gpg.err" >&2; echo "emulator package signature check failed" >&2; exit 1; }
signer=$(awk '$2 == "VALIDSIG" { print $NF }' < <(printf '%s\n' "$status"))
good=$(awk '$2 == "GOODSIG"' < <(printf '%s\n' "$status"))
if [ -z "$good" ] || [ "$signer" != "$AWS_EMULATOR_SIGNER_FINGERPRINT" ]; then
  echo "emulator package signed by '$signer', want $AWS_EMULATOR_SIGNER_FINGERPRINT" >&2
  exit 1
fi

sudo dpkg -i "$work/$deb"
aws-emulator --version
