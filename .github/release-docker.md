
## Run it with Docker

This starts SereneHR and its database. The image is for amd64 and arm64.

```sh
mkdir serenehr && cd serenehr
for file in compose.yaml backup.sh restore.sh SHA256SUMS; do
  curl -fsSLO https://github.com/@REPOSITORY@/releases/download/@TAG@/$file
done
sha256sum --ignore-missing -c SHA256SUMS
chmod +x backup.sh restore.sh
echo SERENEHR_VERSION=@VERSION@ > .env
docker compose up -d --no-build
docker compose run --rm serenehr add-user -email you@example.com -name "Your name" -admin
```

The last line asks for a password. Then open <http://127.0.0.1:8080>. Only your computer can
reach it. Set up [backups](https://github.com/@REPOSITORY@/blob/@TAG@/docs/backup.md) before you
enter real people, and [make one before you upgrade](https://github.com/@REPOSITORY@/blob/@TAG@/docs/upgrade.md).

## Run the program itself

Each archive has one program and the licences of everything in it. It needs PostgreSQL 18:
`serenehr help` lists the settings. The programs for macOS are not signed by Apple, so macOS
warns about them.

## Check what you downloaded

The checksums say that a file arrived whole. These say that it is ours, and need the
[GitHub CLI](https://cli.github.com):

```sh
gh attestation verify compose.yaml --repo @REPOSITORY@
gh attestation verify oci://ghcr.io/@REPOSITORY@:@VERSION@ --repo @REPOSITORY@
```

Image: `ghcr.io/@REPOSITORY@:@VERSION@@@DIGEST@`
