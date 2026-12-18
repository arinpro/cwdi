# The pinned AWS Emulator for make test-integration where it isn't
# installed (macOS, ADR 0012). Built by make emulator-image, which passes
# the pins from tools/versions.env; the build context is tools/.
# The RPM's digest is checked, then its signatures, which must be made by
# the pinned key: the base image already trusts other keys, so rpm -K
# alone would accept them. dnf refuses the package, so rpm installs it.
FROM public.ecr.aws/amazonlinux/amazonlinux:2023-minimal@sha256:383fd7bb58eba4f004be4b99b5fd7fb5fe81906b9c85ff587b8aea1ab7e18e8a

ARG TARGETARCH
ARG AWS_EMULATOR_VERSION
ARG AWS_EMULATOR_RPM_DIGEST_AMD
ARG AWS_EMULATOR_RPM_DIGEST_ARM
ARG AWS_EMULATOR_SIGNER_FINGERPRINT

COPY aws-emulator-key.asc /tmp/aws-emulator-key.asc
RUN set -eu; \
    case "$TARGETARCH" in \
      amd64) arch=x86_64; digest=$AWS_EMULATOR_RPM_DIGEST_AMD ;; \
      arm64) arch=aarch64; digest=$AWS_EMULATOR_RPM_DIGEST_ARM ;; \
      *) echo "unsupported architecture: $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    rpm_file="aws-emulator-${AWS_EMULATOR_VERSION}-1-${arch}.rpm"; \
    curl -fsSL -o "/tmp/$rpm_file" "https://downloads.aws.com/aws-emulator/packages/aws-emulator/LTS/$rpm_file"; \
    echo "$digest  /tmp/$rpm_file" | sha256sum -c -; \
    rpm --import /tmp/aws-emulator-key.asc; \
    rpm -K "/tmp/$rpm_file" | grep -q 'digests signatures OK'; \
    key_id=$(printf '%s' "$AWS_EMULATOR_SIGNER_FINGERPRINT" | tr 'A-F' 'a-f' | cut -c25-40); \
    signers=$(rpm -qp --qf '%{SIGPGP:pgpsig}\n%{RSAHEADER:pgpsig}\n' "/tmp/$rpm_file" | sed 's/.*Key ID //' | sort -u); \
    if [ -z "$key_id" ] || [ "$signers" != "$key_id" ]; then \
      echo "RPM signed by '$signers', want key $key_id" >&2; exit 1; \
    fi; \
    rpm -i "/tmp/$rpm_file"; \
    rm -f "/tmp/$rpm_file" /tmp/aws-emulator-key.asc

# The emulator listens inside the container, so it binds every address;
# tests publish its port on 127.0.0.1 only.
ENV EMULATOR_BIND_ADDRESS=0.0.0.0 EMULATOR_TELEMETRY=off
ENTRYPOINT ["aws-emulator", "--telemetry", "off"]
