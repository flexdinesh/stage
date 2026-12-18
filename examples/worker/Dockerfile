# A Stage worker image: on every start it joins the main server with an
# enrollment key (a no-op once joined), runs the worker in the foreground and
# connects the harnesses listed in STAGE_CONNECT. Guide: README.md.
#
#   docker build --build-arg STAGE_VERSION=<version> -t stage-worker .
#
# STAGE_VERSION must match the main server's release (the same API version).
FROM debian:bookworm-slim

ARG STAGE_VERSION
RUN test -n "$STAGE_VERSION" || { echo "build with --build-arg STAGE_VERSION=<the main server's release>" >&2; exit 2; }

# The installer needs curl, tar and sha256sum; harness work needs git.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git tar \
 && rm -rf /var/lib/apt/lists/*

COPY entrypoint.sh /usr/local/bin/stage-worker-entrypoint
RUN chmod 0755 /usr/local/bin/stage-worker-entrypoint \
 && useradd --create-home --uid 1000 stage \
 && install -d -o stage -g stage -m 0700 /var/lib/stage
USER stage
ENV HOME=/home/stage \
    PATH=/home/stage/.local/bin:$PATH \
    # The worker dir (worker.json, host-id, credentials): mount a volume here
    # to keep the machine across rebuilds without --id.
    STAGE_DATA_DIR=/var/lib/stage \
    STAGE_JOIN_KEY_FILE=/run/secrets/stage-enrollment-key

# The container runs the worker in the foreground.
RUN curl -fsSL "https://raw.githubusercontent.com/flexdinesh/stage/v${STAGE_VERSION}/scripts/install-worker.sh" -o /tmp/install-worker.sh \
 && sh /tmp/install-worker.sh --version "$STAGE_VERSION" \
 && rm /tmp/install-worker.sh

VOLUME ["/var/lib/stage"]
ENTRYPOINT ["/usr/local/bin/stage-worker-entrypoint"]
