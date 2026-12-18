# ADR 0010: Release signing with Sigstore attestations

- Status: proposed
- Date: 2026-12-18
- Deciders: Oleh

## Context
M2 puts the backend on the remote host, and families install the home agent (ADR 0009, row I1). Each person who runs a release image must be able to check where it came from. Oleh asked on 2026-12-18 for the industry-standard way to sign releases. This moves signed releases from M4 to M2.

Constraints:
1. Tools must be free (roadmap). The repo is public.
2. No long-lived signing key. A key in CI can leak, and a key with Oleh can get lost.
3. Only Oleh creates a release tag (checklist U2).
4. CI builds `amd64` and `arm64` images and pushes them to GitHub Container Registry (ADR 0009). The remote host pins each image by digest (checklist U4).

## Options
1. Checksums only. CI writes the image digests in the release notes. Pros: simple, no key. Cons: a digest shows that an image did not change, but not who built it. Cost: free.
2. GPG signatures. Oleh signs with his own key. Pros: well known. Cons: a long-lived key; Oleh signs by hand; few people verify GPG; GPG does not sign images in a registry. Cost: free.
3. Sigstore keyless attestations with GitHub artifact attestations. The release workflow gets a short-lived Sigstore certificate for its own identity, and signs provenance and an SBOM for each image digest. Pros: no key to keep; the signature names the repo, the workflow and the tag; anyone verifies with `gh attestation verify`; the attestations are in the public Sigstore transparency log. Cons: trust depends on GitHub and Sigstore; verification needs the GitHub CLI or a Sigstore client. Cost: free for public repos.
4. `cosign` with a key pair. Pros: works with any registry; verification needs only `cosign`. Cons: a long-lived key that CI must hold as a secret. Cost: free.

## Decision
Option 3, with the digests of option 1 in the release notes. It is the only option with no long-lived key that also proves which workflow built an image.

Release workflow (`.github/workflows/release.yml`):
1. A tag `backend-vX.Y.Z` or `agent-vX.Y.Z` starts the workflow. The workflow refuses a tag on a commit that is not on `main`.
2. The workflow builds `linux/amd64` and `linux/arm64` images on native GitHub runners. It builds from the tagged source with no build cache.
3. The workflow pushes each image to GitHub Container Registry by digest, then joins them in one multi-arch index with the version tag.
4. The workflow attests provenance (SLSA v1) for each image and for the index with `actions/attest-build-provenance`.
5. The workflow attests an SPDX SBOM for each image with `actions/attest`. Syft (`anchore/sbom-action`) makes the SBOM.
6. The workflow pushes the attestations to the registry and stores them in GitHub.
7. The workflow creates the GitHub release. The release notes give the digests and the verify command.
8. A manual run (`workflow_dispatch`) and a pull request that changes the release inputs are dry runs. They build both images and push nothing.
9. Each action is pinned by commit SHA. Each job has only the permissions that it needs.

Verification: [`docs/playbooks/release.md`](../playbooks/release.md). Oleh verifies each image before he deploys it to the remote host.

## Consequences
- Easier: there is no signing key to keep, rotate or lose. Anyone can check that an image came from this repo, this workflow and a tag on `main`.
- Easier: the remote host compose file pins the digest from the release notes (checklist U4).
- Harder: an attacker with write access to `main` and the right to push tags can still make a valid release. Branch protection and checklist U2 limit this.
- Harder: verification depends on GitHub and the public Sigstore instance. If the repo becomes private, the free public instance no longer applies.
- This ADR does not cover home agent packages (row I1). They get attestations in the same way, in their own brief.
- This ADR does not cover an update channel on a device (checklist U1). That needs a key that Oleh holds and its own ADR.
- Glossary: adds release tag, image digest, attestation, provenance, SBOM and Sigstore.
- Checklist: changes U3 (in place for images) and U4 (digests in the release notes).
- Roadmap: signed releases with SBOM move from M4 to M2.
- Revisit if GitHub charges for attestations, or if a device installs updates by itself (U1).
