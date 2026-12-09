# Security policy

## Supported versions

Only the [latest release](https://github.com/arieladasme/cs2-watch/releases/latest) receives security fixes.

## Reporting a vulnerability

Please **do not open a public issue**. Report it privately through
[GitHub security advisories](https://github.com/arieladasme/cs2-watch/security/advisories/new).

Include the affected version, steps to reproduce and the impact you expect. You will get a first answer
within a week; once a fix is released, the advisory is published with credit to the reporter unless you
prefer otherwise.

## Verifying a download

Every release binary is built by GitHub Actions from a tagged commit, with no manual step in between, and
carries a signed [build provenance attestation](https://docs.github.com/actions/security-guides/using-artifact-attestations-to-establish-provenance-for-builds).
With the [GitHub CLI](https://cli.github.com/):

```sh
gh attestation verify cs2-watch-v1.2.3-windows-amd64.zip -R arieladasme/cs2-watch
```

A passing check proves the file came from this repository's release workflow and was not modified
afterwards. `SHA256SUMS.txt` in each release lists the checksums of all archives.

The binaries are not code-signed, so Windows SmartScreen may warn on first run. The attestation above is
the way to confirm the file is genuine.
