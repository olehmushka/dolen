# Playbook: release images

Oleh runs this playbook. It makes a release of the backend or the home agent, and verifies it. Anyone can run the verify part. Decision: [ADR 0010](../adr/0010-release-signing.md). Workflow: [`.github/workflows/release.yml`](../../.github/workflows/release.yml).

Out of scope: home agent packages (row I1) and the deploy to the remote host (row K1).

## Release tags

| Component | Release tag | Image |
| --- | --- | --- |
| backend | `backend-vX.Y.Z` | `ghcr.io/olehmushka/dolen-backend` |
| home agent | `agent-vX.Y.Z` | `ghcr.io/olehmushka/dolen-agent` |

A release tag may have a pre-release part, for example `agent-v0.2.0-rc.1`. The workflow then marks the GitHub release as a pre-release.

## Preconditions

1. The commit to release is on `main`, and `ci-ok` passed on it.
2. The last dry run of the release workflow passed. A pull request that changes a `Dockerfile` or `release.yml` runs one. To start one by hand:

   ```sh
   gh workflow run release.yml -f component=both
   ```

3. You have a current GitHub CLI, signed in (`gh auth status`). The flags below exist in version 2.87.

## Make a release

1. Update your local `main`:

   ```sh
   git switch main && git pull --ff-only
   ```

2. Make an annotated tag. Use the component and the version:

   ```sh
   git tag -a backend-v0.2.0 -m "backend v0.2.0"
   ```

3. Push only that tag:

   ```sh
   git push origin backend-v0.2.0
   ```

4. Watch the workflow until it ends:

   ```sh
   gh run watch "$(gh run list --workflow release.yml --limit 1 --json databaseId --jq '.[0].databaseId')"
   ```

5. Open the release and copy the digest of the multi-arch index:

   ```sh
   gh release view backend-v0.2.0
   ```

6. Do the steps in "Verify a release" below.
7. Record the release in `docs/releases.md`, with the tag and the index digest.

If the workflow fails, do not move the tag. Fix the cause on `main`, then release the next patch version.

## Verify a release

Do these steps for each image before you deploy it. `IMAGE` and `DIGEST` come from the release notes.

1. Set the image and the digest:

   ```sh
   IMAGE=ghcr.io/olehmushka/dolen-backend
   DIGEST=sha256:<index digest from the release notes>
   TAG=backend-v0.2.0
   ```

2. Verify the provenance. The command must print `✓ Verification succeeded!`:

   ```sh
   gh attestation verify "oci://${IMAGE}@${DIGEST}" \
     --repo olehmushka/dolen \
     --signer-workflow olehmushka/dolen/.github/workflows/release.yml \
     --source-ref "refs/tags/${TAG}" \
     --deny-self-hosted-runners
   ```

3. Verify the SBOM of one architecture. Use the `linux/amd64` or `linux/arm64` digest from the release notes:

   ```sh
   gh attestation verify "oci://${IMAGE}@sha256:<linux/arm64 digest>" \
     --repo olehmushka/dolen \
     --signer-workflow olehmushka/dolen/.github/workflows/release.yml \
     --predicate-type https://spdx.dev/Document/v2.3
   ```

4. Check that the tag still points to the verified digest:

   ```sh
   docker buildx imagetools inspect "${IMAGE}:${TAG#*-v}" --format '{{json .Manifest}}' | jq -r .digest
   ```

   The output must be the same as `DIGEST`. If it is not, do not deploy. Tell Oleh.

The remote host compose file pins `IMAGE@DIGEST`, not the version tag (checklist U4).

Notes:
- `gh attestation verify` gets the attestation from GitHub. To get it from the registry instead, add `--bundle-from-oci`.
- The attestations are signed with the public Sigstore instance. They are also in the Rekor transparency log.
