# Dolen home agent. Build context: agent/.
# Keep the Rust version in step with rust-toolchain.toml. Bookworm (glibc 2.36)
# so binaries also run on Raspberry Pi OS bookworm, not only trixie.
FROM rust:1.100.1-slim-bookworm AS base
WORKDIR /src
# rust-toolchain.toml pins the same version; this skips installing its extra target.
ENV RUSTUP_TOOLCHAIN=1.100.1
COPY Cargo.toml Cargo.lock ./
COPY crates/dolen-agent/Cargo.toml crates/dolen-agent/
# Stub sources so dependencies build in their own cached layer.
RUN mkdir -p crates/dolen-agent/src \
    && echo 'fn main() {}' > crates/dolen-agent/src/main.rs \
    && touch crates/dolen-agent/src/lib.rs

# Cross-build for the Pi hub: `make agent-aarch64` exports the binary to agent/dist/.
FROM base AS build-aarch64
ENV CARGO_TARGET_AARCH64_UNKNOWN_LINUX_GNU_LINKER=aarch64-linux-gnu-gcc
RUN apt-get update \
    && apt-get install -y --no-install-recommends gcc-aarch64-linux-gnu libc6-dev-arm64-cross \
    && rm -rf /var/lib/apt/lists/* \
    && rustup target add aarch64-unknown-linux-gnu
RUN cargo build --locked --release --target aarch64-unknown-linux-gnu \
    && rm -rf crates/dolen-agent/src
COPY crates crates
RUN touch crates/dolen-agent/src/main.rs crates/dolen-agent/src/lib.rs \
    && cargo build --locked --release --target aarch64-unknown-linux-gnu \
    && cp target/aarch64-unknown-linux-gnu/release/dolen-agent /dolen-agent

FROM scratch AS aarch64
COPY --from=build-aarch64 /dolen-agent /dolen-agent-aarch64-linux-gnu

# Native build for the Compose stack.
FROM base AS build
RUN cargo build --locked --release && rm -rf crates/dolen-agent/src
COPY crates crates
RUN touch crates/dolen-agent/src/main.rs crates/dolen-agent/src/lib.rs \
    && cargo build --locked --release \
    && cp target/release/dolen-agent /dolen-agent \
    && mkdir -p /out/var/lib/dolen/agent && chmod 0700 /out/var/lib/dolen/agent

FROM gcr.io/distroless/cc-debian12:nonroot
COPY --from=build /dolen-agent /dolen-agent
# Buffer directory (#16), owned by nonroot so a fresh named volume inherits it.
COPY --from=build --chown=nonroot:nonroot /out/var/lib/dolen /var/lib/dolen
USER nonroot:nonroot
ENTRYPOINT ["/dolen-agent"]
CMD ["--config", "/etc/dolen/agent.toml"]
