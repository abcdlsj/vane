# Releasing Vane

This runbook documents the canonical release process for Vane (`abcdlsj/vane`).

## Single Source of Truth

- `VERSION` at the repository root is the single version source for desktop builds (`Vane.app`, `vane`, `vaned`), `Info.plist` (`CFBundleShortVersionString`), and the GitHub Actions release gate.
- `.github/workflows/release.yml` rejects any tag `vX.Y.Z` that does not match `VERSION`, and verifies the packaged `CFBundleShortVersionString` inside both `arm64` and `x64` DMGs before publishing.

## Pre-release Verification

1. Run Go tests and frontend production build:
   ```sh
   CGO_ENABLED=1 go test -count=1 ./...
   (cd frontend && npx tsc --noEmit && npm run build)
   ```
2. Update `VERSION` to `X.Y.Z`.
3. Add a `## [X.Y.Z]` section to `CHANGELOG.md` (keep the top summary concise and self-contained; `release.yml` extracts this section into GitHub Release notes and `latest.json`).
4. Commit and push to `main`, wait for `ci.yml` to turn green.

## Tagging & Publishing

```sh
git tag -a vX.Y.Z -m "release vX.Y.Z"
git push origin vX.Y.Z
```

`release.yml` will automatically:
1. Verify tag `vX.Y.Z` matches `VERSION`.
2. Build and package `Vane_vX.Y.Z_macos_arm64.{dmg,app.zip}` and `Vane_vX.Y.Z_macos_x64.{dmg,app.zip}` with `MACOSX_DEPLOYMENT_TARGET=13.0` (`vtool` verified) and bundled `sing-box`.
3. Generate `SHA256SUMS.txt` and `vane.rb` (Homebrew Cask with `on_arm` / `on_intel` checksums, syntax-checked with `ruby -c`).
4. When `UPDATE_SIGNING_KEY` is configured in GitHub Actions secrets, generate and verify Ed25519-signed `latest.json` + `latest.json.sig` via `scripts/generate-update-manifest.py`.
5. Publish the GitHub Release with all assets attached.

## Provisioning Ed25519 Auto-Update Signing (One-Time Setup)

1. Generate an Ed25519 keypair locally (never commit the private key):
   ```sh
   openssl genpkey -algorithm ED25519 -out vane-update-signing.pem
   openssl pkey -in vane-update-signing.pem -pubout -outform DER | tail -c 32 | base64
   ```
2. Store the full PEM contents of `vane-update-signing.pem` in GitHub repository secret `UPDATE_SIGNING_KEY` (`abcdlsj/vane` → Settings → Secrets and variables → Actions).
3. Paste the 44-character base64 public key into `UpdatePubKeyB64` in `internal/updater/updater.go` and commit.
4. Securely delete `vane-update-signing.pem` from local disk (or archive in a password manager).

## Syncing Homebrew Tap

After the GitHub Release is published, copy the attached `vane.rb` asset into `abcdlsj/homebrew-tap` under `Casks/vane.rb`, verify with `brew audit --cask`, and push.
